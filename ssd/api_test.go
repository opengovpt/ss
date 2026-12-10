package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	}
	if !foundPrep {
		t.Fatal("expected ss_prepare_remuneracoes on MCP")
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
