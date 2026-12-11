package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/opengovpt/ss"
	"github.com/opengovpt/ss/ssd/internal/fake"
)

const (
	testNISS   = "20000073112"
	testWorker = "11234567892"
	testReader = "reader-token-abcdefghijklmnopqrstuvwxyz"
	testAppr   = "approver-token-1234567890abcdefghijklmn"
)

func setupTestService(t *testing.T) (*service, http.Handler, *httptest.Server) {
	t.Helper()
	psi := httptest.NewServer(fake.New(testNISS, "secretpass").Handler())
	t.Cleanup(psi.Close)

	client, err := ss.NewClient(ss.Config{
		BaseURL:  psi.URL,
		NISS:     testNISS,
		Password: "secretpass",
	})
	if err != nil {
		t.Fatal(err)
	}
	s, h := newService(client, ss.EnvQuality, testNISS, testReader, testAppr, slog.New(slog.DiscardHandler))
	return s, h, psi
}

func TestRESTAndHumanApprovalFlow(t *testing.T) {
	_, h, _ := setupTestService(t)
	ts := httptest.NewServer(h)
	defer ts.Close()

	// Unauthenticated request rejected.
	resp, err := http.Get(ts.URL + "/v1/ss/avisos")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// Reader can query read-only endpoints.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/ss/valores-apurados/mensal?anoMes=202601", nil)
	req.Header.Set("Authorization", "Bearer "+testReader)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"effectiveRatePct":34.75`) {
		t.Fatalf("unexpected mensal response (%d): %s", resp.StatusCode, body)
	}

	// Reader prepares a remuneration submission.
	prepPayload := `{"valores":[{"nissTrabalhador":11234567892,"anoMes":"202601","tipoQualificacao":"TCO","naturezaRemuneracao":"P","dias":30,"valor":1500,"acerto":"NAO"}]}`
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/v1/ss/prepare-remuneracoes", strings.NewReader(prepPayload))
	req.Header.Set("Authorization", "Bearer "+testReader)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sub Submission
	_ = json.NewDecoder(resp.Body).Decode(&sub)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || sub.ID == "" || sub.Status != "pending" {
		t.Fatalf("prepare-remuneracoes failed: %d %+v", resp.StatusCode, sub)
	}

	// Reader CANNOT confirm.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+sub.ConfirmURL, nil)
	req.Header.Set("Authorization", "Bearer "+testReader)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reader confirm must return 401, got %d", resp.StatusCode)
	}

	// Approver confirms -> sent to fake PSi.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+sub.ConfirmURL, nil)
	req.Header.Set("Authorization", "Bearer "+testAppr)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sent Submission
	_ = json.NewDecoder(resp.Body).Decode(&sent)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || sent.Status != "sent" {
		t.Fatalf("approver confirm failed: %d %+v", resp.StatusCode, sent)
	}

	// Second confirm returns 409.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+sub.ConfirmURL, nil)
	req.Header.Set("Authorization", "Bearer "+testAppr)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second confirm must return 409, got %d", resp.StatusCode)
	}
}

func TestMCPIsolationAndScrubbing(t *testing.T) {
	_, h, _ := setupTestService(t)
	ts := httptest.NewServer(h)
	defer ts.Close()

	// Verify MCP exposes reads & prepare-* tools, NEVER confirm/cancel/clear.
	ctx := context.Background()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+testReader)
			return http.DefaultTransport.RoundTrip(r)
		})},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	foundPrep := false
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(tool.Name, "confirm_submission") || strings.Contains(tool.Name, "cancel_submission") || strings.Contains(tool.Name, "clear_submissions") {
			t.Fatalf("approver-only tool leaked onto MCP: %s", tool.Name)
		}
		if tool.Name == "ss_prepare_remuneracoes" {
			foundPrep = true
		}
		if tool.Name == "ss_check_situacao_contributiva" {
			t.Fatal("ASCD-O113 must be behind human confirmation (ss_prepare_situacao_contributiva), not direct read tool")
		}
	}
	if !foundPrep {
		t.Fatal("expected ss_prepare_remuneracoes on MCP")
	}

	// B3: Huge JSON array on MCP validate-remuneracoes must fail fast with 422 (no memory blowup).
	giant := make([]map[string]any, 1500)
	for i := range giant {
		giant[i] = map[string]any{}
	}
	bigRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "ss_validate_remuneracoes",
		Arguments: map[string]any{"nissEE": testNISS, "valores": giant},
	})
	if err != nil || !bigRes.IsError {
		t.Fatalf("expected MCP error on 1500-element array, res=%+v err=%v", bigRes, err)
	}

	// Spoofed Mcp-Method: subscriptions/listen with case-variant METHOD key must be rejected 400.
	spoof := `{"jsonrpc":"2.0","id":1,"method":"tools/call","METHOD":"subscriptions/listen","params":{"name":"ss_validate_niss","arguments":{"niss":"20000073112"}}}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(spoof))
	req.Header.Set("Authorization", "Bearer "+testReader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Method", "subscriptions/listen")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on spoofed subscriptions/listen, got %d", resp.StatusCode)
	}

	// Verify -32022 preserves data.supported and 64-bit ID survives scrubbing.
	raw := []byte(`{"jsonrpc":"2.0","id":9007199254740993,"error":{"code":-32022,"message":"secret detail","data":{"supported":["2025-03-26"],"extra":"drop"}}}`)
	scrubbed, ok := scrubJSONRPCBytes(raw)
	if !ok {
		t.Fatal("expected scrubJSONRPCBytes true")
	}
	s := string(scrubbed)
	if !strings.Contains(s, "9007199254740993") || !strings.Contains(s, "2025-03-26") || strings.Contains(s, "secret detail") || strings.Contains(s, "extra") {
		t.Fatalf("unexpected scrubbed payload: %s", s)
	}
}

func TestScrubSSEStreaming(t *testing.T) {
	line := []byte("data: {\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32602,\"message\":\"leaked PII 20000073112\",\"data\":{\"x\":1}}}\n")
	out := scrubSSELine(line)
	if bytes.Contains(out, []byte("leaked PII")) || !bytes.Contains(out, []byte(`"invalid params"`)) {
		t.Fatalf("unexpected SSE scrub: %s", out)
	}
}

func TestAdversarialDaemonFixes(t *testing.T) {
	// B2: Slow upstream + caller abort mid-confirm MUST NOT cancel write or store "failed".
	var upstreamHits atomic.Int32
	slowPSi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/valores-remuneracao/"):
			upstreamHits.Add(1)
			time.Sleep(250 * time.Millisecond)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"comprovativoEntrega":"comp-123"}`))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/confirmar"):
			// Return HTTP 201 with undecodable JSON -> MUST record "unknown", not "failed".
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{corrupt`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer slowPSi.Close()

	c, err := ss.NewClient(ss.Config{BaseURL: slowPSi.URL, NISS: testNISS, Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	s, h := newService(c, ss.EnvQuality, testNISS, testReader, testAppr, slog.New(slog.DiscardHandler))
	ts := httptest.NewServer(h)
	defer ts.Close()

	// Stage #1 (remuneracoes).
	prepPayload := `{"valores":[{"nissTrabalhador":11234567892,"anoMes":"202601","tipoQualificacao":"TCO","naturezaRemuneracao":"P","dias":30,"valor":1500,"acerto":"NAO"}]}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/ss/prepare-remuneracoes", strings.NewReader(prepPayload))
	req.Header.Set("Authorization", "Bearer "+testReader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sub1 Submission
	_ = json.NewDecoder(resp.Body).Decode(&sub1)
	resp.Body.Close()

	// Wrong ?sha256= must be rejected with 409.
	badShaReq, _ := http.NewRequest(http.MethodPost, ts.URL+sub1.ConfirmURL+"?sha256=deadbeef", nil)
	badShaReq.Header.Set("Authorization", "Bearer "+testAppr)
	badShaResp, err := http.DefaultClient.Do(badShaReq)
	if err != nil {
		t.Fatal(err)
	}
	badShaResp.Body.Close()
	if badShaResp.StatusCode != http.StatusConflict {
		t.Fatalf("mismatched sha256 want 409, got %d", badShaResp.StatusCode)
	}

	// Abort caller context after 50ms while upstream takes 250ms -> send MUST finish as "sent"!
	abortCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	cReq, _ := http.NewRequestWithContext(abortCtx, http.MethodPost, ts.URL+sub1.ConfirmURL+"?sha256="+sub1.SHA256, nil)
	cReq.Header.Set("Authorization", "Bearer "+testAppr)
	_, _ = http.DefaultClient.Do(cReq)
	s.waitInFlight(5 * time.Second)
	got1, err := s.submissions.get(sub1.ID)
	if err != nil || got1.Status != "sent" || upstreamHits.Load() != 1 {
		t.Fatalf("aborted confirm must still complete as sent: got=%+v hits=%d err=%v", got1, upstreamHits.Load(), err)
	}

	// Stage #2 (confirmar obrigacao) where server returns HTTP 201 corrupt JSON -> status MUST be "unknown"!
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/ss/prepare-confirmar-obrigacao", strings.NewReader(`{}`))
	req2.Header.Set("Authorization", "Bearer "+testReader)
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	var sub2 Submission
	_ = json.NewDecoder(resp2.Body).Decode(&sub2)
	resp2.Body.Close()

	cReq2, _ := http.NewRequest(http.MethodPost, ts.URL+sub2.ConfirmURL, nil)
	cReq2.Header.Set("Authorization", "Bearer "+testAppr)
	cResp2, err := http.DefaultClient.Do(cReq2)
	if err != nil {
		t.Fatal(err)
	}
	var done2 Submission
	_ = json.NewDecoder(cResp2.Body).Decode(&done2)
	cResp2.Body.Close()
	if done2.Status != "unknown" {
		t.Fatalf("HTTP 201 decode error must record status=unknown, got %+v", done2)
	}

	// B3: REST validate-remuneracoes with 10,000 empty objects fails fast with 422 (never reaches Huma blowup).
	giantBody := `{"nissEE":"20000073112","valores":[` + strings.Repeat("{},", 10000) + `{}]}`
	gReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/ss/validate-remuneracoes", strings.NewReader(giantBody))
	gReq.Header.Set("Authorization", "Bearer "+testReader)
	gReq.Header.Set("Content-Type", "application/json")
	gResp, err := http.DefaultClient.Do(gReq)
	if err != nil {
		t.Fatal(err)
	}
	gResp.Body.Close()
	if gResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("giant array REST want 422, got %d", gResp.StatusCode)
	}

	// SF: Client input validation error returns 422 (NOT 502).
	badReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/ss/conta-corrente/valores-a-pagamento?nissRepresentado=bad", nil)
	badReq.Header.Set("Authorization", "Bearer "+testReader)
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid nissRepresentado want 422, got %d", badResp.StatusCode)
	}

	// SF: prepare-cancelar-pagamento rejects free text and >12-digit IDs BEFORE staging.
	for _, badID := range []string{"60569111 · teste de leitura", "1234567890123"} {
		body, _ := json.Marshal(map[string]string{"identificadorDocumento": badID})
		pReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/ss/prepare-cancelar-pagamento", bytes.NewReader(body))
		pReq.Header.Set("Authorization", "Bearer "+testReader)
		pReq.Header.Set("Content-Type", "application/json")
		pResp, err := http.DefaultClient.Do(pReq)
		if err != nil {
			t.Fatal(err)
		}
		pResp.Body.Close()
		if pResp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("prepare-cancelar-pagamento(%q) want 422, got %d", badID, pResp.StatusCode)
		}
	}

	// B3: Submission store enforces 16 MiB byte cap.
	store := newSubmissionStore()
	chunk := bytes.Repeat([]byte("A"), 6<<20)
	for i := 0; i < 2; i++ {
		if _, err := store.add("op", "quality", "s", chunk, nil); err != nil {
			t.Fatalf("add %d failed: %v", i, err)
		}
	}
	if _, err := store.add("op", "quality", "s", chunk, nil); err == nil {
		t.Fatal("expected 3rd 6 MiB payload to be refused over 16 MiB cap")
	}

	// Secret file helper trims trailing CRLF and rejects group/world-readable files on Unix.
	sf := filepath.Join(t.TempDir(), "sec")
	if err := os.WriteFile(sf, []byte(testReader+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := readSecretFile(sf); err != nil || got != testReader {
		t.Fatalf("readSecretFile got %q err=%v", got, err)
	}
	badSF := filepath.Join(t.TempDir(), "sec-world")
	if err := os.WriteFile(badSF, []byte(testReader+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readSecretFile(badSF); err == nil {
		t.Fatal("expected readSecretFile to reject 0644 file")
	}
}

func TestRound2HardeningDaemon(t *testing.T) {
	// SF1: Monotonic Seq ordering guarantees FIFO even for rapid same-second additions and after finish().
	store := newSubmissionStore()
	var ids []string
	for i := 0; i < 20; i++ {
		sub, err := store.add("op", "quality", "s", []byte(`{"n":1}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if sub.Seq != uint64(i+1) {
			t.Fatalf("expected Seq=%d, got %d", i+1, sub.Seq)
		}
		ids = append(ids, sub.ID)
	}
	list := store.list()
	for i, sub := range list {
		if sub.ID != ids[i] {
			t.Fatalf("FIFO order broken at index %d: got %s want %s", i, sub.ID, ids[i])
		}
	}
	// Finish first item -> must keep its Seq (and clear send func) without jumping order.
	if _, err := store.take(ids[0], ""); err != nil {
		t.Fatal(err)
	}
	store.finish(ids[0], map[string]any{"ok": true}, nil)
	list2 := store.list()
	if list2[0].ID != ids[0] || list2[0].Seq != 1 {
		t.Fatalf("finish() altered submission order: first=%+v", list2[0])
	}

	// SF1: appMode requires ?sha256= on /confirm.
	psi := httptest.NewServer(fake.New(testNISS, "secretpass").Handler())
	defer psi.Close()
	c, err := ss.NewClient(ss.Config{BaseURL: psi.URL, NISS: testNISS, Password: "secretpass"})
	if err != nil {
		t.Fatal(err)
	}
	_, appH := newServiceWithOpts(c, ss.EnvQuality, testNISS, testReader, testAppr, true, slog.New(slog.DiscardHandler))
	appTS := httptest.NewServer(appH)
	defer appTS.Close()

	// SF4: Raw JSON integer numeroPedido (12345) must pass BOTH REST and MCP validation!
	intNumBody := `{"valores":[{"nissTrabalhador":11234567892,"anoMes":"202601","tipoQualificacao":"TCO","naturezaRemuneracao":"P","dias":30,"valor":1500,"numeroPedido":12345,"acerto":"NAO"}]}`
	req, _ := http.NewRequest(http.MethodPost, appTS.URL+"/v1/ss/prepare-remuneracoes", strings.NewReader(intNumBody))
	req.Header.Set("Authorization", "Bearer "+testReader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sub Submission
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("REST integer numeroPedido failed (%d): %s", resp.StatusCode, bodyBytes)
	}
	_ = json.Unmarshal(bodyBytes, &sub)

	// Confirm without ?sha256= in appMode must return 409.
	noShaReq, _ := http.NewRequest(http.MethodPost, appTS.URL+sub.ConfirmURL, nil)
	noShaReq.Header.Set("Authorization", "Bearer "+testAppr)
	noShaResp, err := http.DefaultClient.Do(noShaReq)
	if err != nil {
		t.Fatal(err)
	}
	noShaResp.Body.Close()
	if noShaResp.StatusCode != http.StatusConflict {
		t.Fatalf("appMode confirm without sha256 want 409, got %d", noShaResp.StatusCode)
	}

	// Confirm WITH ?sha256= succeeds.
	okReq, _ := http.NewRequest(http.MethodPost, appTS.URL+sub.ConfirmURL+"?sha256="+sub.SHA256, nil)
	okReq.Header.Set("Authorization", "Bearer "+testAppr)
	okResp, err := http.DefaultClient.Do(okReq)
	if err != nil {
		t.Fatal(err)
	}
	var sent Submission
	_ = json.NewDecoder(okResp.Body).Decode(&sent)
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK || sent.Status != "sent" {
		t.Fatalf("appMode confirm with sha256 failed: %d %+v", okResp.StatusCode, sent)
	}

	// SF4: MCP also accepts integer numeroPedido AND rejects float numeroPedido.
	ctx := context.Background()
	mc := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := mc.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: appTS.URL + "/mcp",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+testReader)
			return http.DefaultTransport.RoundTrip(r)
		})},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	resInt, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "ss_validate_remuneracoes",
		Arguments: map[string]any{
			"nissEE": testNISS,
			"valores": []map[string]any{{
				"nissTrabalhador":     11234567892,
				"anoMes":              "202601",
				"tipoQualificacao":    "TCO",
				"naturezaRemuneracao": "P",
				"dias":                30,
				"valor":               1500,
				"numeroPedido":        12345,
				"acerto":              "NAO",
			}},
		},
	})
	if err != nil || resInt.IsError {
		t.Fatalf("MCP integer numeroPedido failed: res=%+v err=%v", resInt, err)
	}

	resFloat, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "ss_validate_remuneracoes",
		Arguments: map[string]any{
			"nissEE": testNISS,
			"valores": []map[string]any{{
				"nissTrabalhador":     11234567892,
				"anoMes":              "202601",
				"tipoQualificacao":    "TCO",
				"naturezaRemuneracao": "P",
				"dias":                30,
				"valor":               1500,
				"numeroPedido":        12.5,
				"acerto":              "NAO",
			}},
		},
	})
	if err != nil || !resFloat.IsError {
		t.Fatalf("MCP float numeroPedido should fail validation: res=%+v err=%v", resFloat, err)
	}

	// Nit: prepare-situacao-contributiva invalid nissSolicitante reports nissSolicitante (not nissEE).
	badSolReq, _ := http.NewRequest(http.MethodPost, appTS.URL+"/v1/ss/prepare-situacao-contributiva", strings.NewReader(`{"nissSolicitante":"bad","nissSolicitado":"11234567892"}`))
	badSolReq.Header.Set("Authorization", "Bearer "+testReader)
	badSolReq.Header.Set("Content-Type", "application/json")
	badSolResp, err := http.DefaultClient.Do(badSolReq)
	if err != nil {
		t.Fatal(err)
	}
	badSolBody, _ := io.ReadAll(badSolResp.Body)
	badSolResp.Body.Close()
	if badSolResp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(badSolBody), "nissSolicitante") {
		t.Fatalf("expected 422 mentioning nissSolicitante, got %d: %s", badSolResp.StatusCode, badSolBody)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
