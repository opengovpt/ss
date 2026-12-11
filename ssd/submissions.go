package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/opengovpt/ss"
)

const (
	submitTimeout         = 60 * time.Second
	maxStoredSubs         = 100
	maxStoredPayloadBytes = 16 << 20 // 16 MiB total across all pending previews
)

// Submission is a validated mutating Segurança Social PSi request waiting in memory
// for explicit human approval.
type Submission struct {
	Seq         uint64    `json:"seq"`
	ID          string    `json:"id"`
	Operation   string    `json:"operation"`
	Environment string    `json:"environment"`
	Summary     string    `json:"summary"`
	SHA256      string    `json:"sha256"`
	Status      string    `json:"status" enum:"pending,sending,sent,failed,unknown"`
	Expires     time.Time `json:"expires"`
	PayloadURL  string    `json:"payloadUrl,omitempty"`
	ConfirmURL  string    `json:"confirmUrl"`
	Result      any       `json:"result,omitempty"`
	Error       string    `json:"error,omitempty"`
}

type sendFunc func(ctx context.Context, c *ss.Client) (any, error)

type submissionEntry struct {
	Submission
	payload []byte
	send    sendFunc
}

type submissionStore struct {
	mu      sync.Mutex
	nextSeq uint64
	m       map[string]*submissionEntry
	ttl     time.Duration
}

func newSubmissionStore() *submissionStore {
	return &submissionStore{m: map[string]*submissionEntry{}, ttl: 24 * time.Hour}
}

func (st *submissionStore) sweepLocked() {
	now := time.Now()
	for id, e := range st.m {
		if now.After(e.Expires) && e.Status != "sending" {
			delete(st.m, id)
		}
	}
}

func (st *submissionStore) add(op, env, summary string, payload []byte, send sendFunc) (Submission, error) {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	sum := sha256.Sum256(payload)

	e := &submissionEntry{
		Submission: Submission{
			ID:          id,
			Operation:   op,
			Environment: env,
			Summary:     summary,
			SHA256:      hex.EncodeToString(sum[:]),
			Status:      "pending",
			Expires:     time.Now().Add(st.ttl).UTC().Truncate(time.Second),
			PayloadURL:  "/v1/submissions/" + id + "/payload",
			ConfirmURL:  "/v1/submissions/" + id + "/confirm",
		},
		payload: append([]byte(nil), payload...),
		send:    send,
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	if len(st.m) >= maxStoredSubs {
		return Submission{}, huma.Error429TooManyRequests("too many in-memory submissions; cancel or clear entries first")
	}
	var totalBytes int64
	for _, existing := range st.m {
		totalBytes += int64(len(existing.payload))
	}
	if totalBytes+int64(len(e.payload)) > maxStoredPayloadBytes {
		return Submission{}, huma.Error429TooManyRequests("pending submission memory limit (16 MiB) reached; confirm or cancel existing previews first")
	}
	st.nextSeq++
	e.Seq = st.nextSeq
	st.m[id] = e
	return e.Submission, nil
}

func (st *submissionStore) get(id string) (*submissionEntry, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	e, ok := st.m[id]
	if !ok {
		return nil, huma.Error404NotFound("no such submission preview")
	}
	cp := *e
	if e.payload != nil {
		cp.payload = append([]byte(nil), e.payload...)
	}
	return &cp, nil
}

func (st *submissionStore) list() []Submission {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	out := make([]Submission, 0, len(st.m))
	for _, e := range st.m {
		out = append(out, e.Submission)
	}
	slices.SortFunc(out, func(a, b Submission) int {
		return cmp.Compare(a.Seq, b.Seq)
	})
	return out
}

func (st *submissionStore) remove(id string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	e, ok := st.m[id]
	if !ok {
		return huma.Error404NotFound("no such submission preview")
	}
	if e.Status == "sending" {
		return huma.Error409Conflict("cannot cancel a submission while it is actively sending to Segurança Social")
	}
	delete(st.m, id)
	return nil
}

func (st *submissionStore) sending() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, e := range st.m {
		if e.Status == "sending" {
			return true
		}
	}
	return false
}

func (st *submissionStore) clearCompleted() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	n := 0
	for id, e := range st.m {
		if e.Status == "sent" || e.Status == "failed" || e.Status == "unknown" {
			delete(st.m, id)
			n++
		}
	}
	return n
}

func (st *submissionStore) clearPending() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	n := 0
	for id, e := range st.m {
		if e.Status == "pending" {
			delete(st.m, id)
			n++
		}
	}
	return n
}

func (st *submissionStore) clearAllNonSending() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	n := 0
	for id, e := range st.m {
		if e.Status != "sending" {
			delete(st.m, id)
			n++
		}
	}
	return n
}

func (st *submissionStore) take(id, expectedSHA256 string) (*submissionEntry, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sweepLocked()
	e, ok := st.m[id]
	if !ok {
		return nil, huma.Error404NotFound("no such submission preview")
	}
	if e.Status != "pending" {
		return nil, huma.Error409Conflict("this submission is " + e.Status + "; a submission can only be confirmed once")
	}
	if expectedSHA256 != "" && e.SHA256 != expectedSHA256 {
		return nil, huma.Error409Conflict("submission SHA-256 does not match expected digest")
	}
	e.Status = "sending"
	cp := *e
	if e.payload != nil {
		cp.payload = append([]byte(nil), e.payload...)
	}
	return &cp, nil
}

func isDefiniteFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ss.ErrInvalidInput) {
		return true
	}
	var iss ss.Issue
	if errors.As(err, &iss) {
		return true
	}
	var apiErr *ss.APIError
	if errors.As(err, &apiErr) {
		// Definite non-5xx rejection (4xx or HTTP 200 with non-success CI codigoResultado).
		return apiErr.StatusCode >= 200 && apiErr.StatusCode < 500
	}
	return false
}

func (st *submissionStore) finish(id string, res any, err error) Submission {
	st.mu.Lock()
	defer st.mu.Unlock()
	e, ok := st.m[id]
	if !ok {
		return Submission{ID: id, Status: "unknown", Error: "submission expired while sending; check Segurança Social Direta before retrying"}
	}
	e.payload = nil
	e.send = nil
	e.PayloadURL = ""
	e.Expires = time.Now().Add(st.ttl).UTC().Truncate(time.Second)
	if err != nil {
		if isDefiniteFailure(err) {
			e.Status = "failed"
			e.Error = err.Error()
		} else {
			e.Status = "unknown"
			e.Error = "outcome unknown after transmission (" + err.Error() + "); verify in Segurança Social Direta before retrying"
		}
	} else {
		e.Status = "sent"
		e.Result = res
	}
	return e.Submission
}

func (s *service) registerSubmissions() {
	subTags := []string{"Submissions"}

	type submissionOut struct {
		Body Submission
	}

	// 1. Prepare EEAO-O158 Enviar Remunerações v2
	type prepRemIn struct {
		Body struct {
			NISSEE  string                      `json:"nissEE,omitempty" doc:"Employer NISS (defaults to active session NISS)."`
			Valores []ss.ValorRemuneracaoAcerto `json:"valores" doc:"Validated SCC v2 remuneration lines."`
		}
	}
	add(s, huma.Operation{
		OperationID: "prepare-remuneracoes",
		Method:      http.MethodPost,
		Path:        "/v1/ss/prepare-remuneracoes",
		Tags:        subTags,
		Summary:     "Prepare sending remuneration values (EEAO-O158) for human confirmation",
		Description: "Validates all remuneration lines and stages an in-memory preview. Nothing is transmitted to Segurança Social until confirmed with the approver token.",
	}, true, false, false, func(ctx context.Context, in *prepRemIn) (*submissionOut, error) {
		sessNISS, _ := s.hasSession()
		ee, err := s.resolveNISSEE(in.Body.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		if issues := ss.CheckRemuneracoes(ee, in.Body.Valores); len(issues) > 0 {
			details := make([]error, len(issues))
			for i, iss := range issues {
				details[i] = &huma.ErrorDetail{Location: iss.Field, Message: iss.Error()}
			}
			return nil, huma.Error422UnprocessableEntity("remuneration validation failed", details...)
		}
		valores := append([]ss.ValorRemuneracaoAcerto(nil), in.Body.Valores...)
		var total float64
		for _, v := range valores {
			total += v.Valor
		}
		raw, _ := json.MarshalIndent(map[string]any{"nissEE": ee, "valores": valores}, "", "  ")
		summary := fmt.Sprintf("Enviar %d registo(s) de remuneração · EE %s · total %.2f €", len(valores), ee, total)
		sub, err := s.addPrepared("EEAO-O158(EnviarRemuneracoes)", summary, raw, func(ctx context.Context, c *ss.Client) (any, error) {
			return c.EnviarRemuneracoes(ctx, ee, valores)
		})
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: sub}, nil
	})

	// 2. Prepare EEAO-O173 Confirmar Obrigação Contributiva v2
	type prepConfIn struct {
		Body struct {
			NISSEE string `json:"nissEE,omitempty" doc:"Employer NISS (defaults to active session NISS)."`
		}
	}
	add(s, huma.Operation{
		OperationID: "prepare-confirmar-obrigacao",
		Method:      http.MethodPost,
		Path:        "/v1/ss/prepare-confirmar-obrigacao",
		Tags:        subTags,
		Summary:     "Prepare confirming monthly contributory obligation (EEAO-O173) for human approval",
	}, true, false, false, func(ctx context.Context, in *prepConfIn) (*submissionOut, error) {
		sessNISS, _ := s.hasSession()
		ee, err := s.resolveNISSEE(in.Body.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		raw, _ := json.MarshalIndent(map[string]any{"nissEE": ee, "operation": "EEAO-O173"}, "", "  ")
		summary := fmt.Sprintf("Confirmar obrigação contributiva mensal · EE %s", ee)
		sub, err := s.addPrepared("EEAO-O173(ConfirmarObrigacao)", summary, raw, func(ctx context.Context, c *ss.Client) (any, error) {
			return c.ConfirmarObrigacao(ctx, ee)
		})
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: sub}, nil
	})

	// 3. Prepare CI-O084 Pedir Emissão Documento de Pagamento
	type prepEmissaoIn struct {
		Body ss.PedidoEmissaoPagamentoRequest
	}
	add(s, huma.Operation{
		OperationID: "prepare-emissao-pagamento",
		Method:      http.MethodPost,
		Path:        "/v1/ss/prepare-emissao-pagamento",
		Tags:        subTags,
		Summary:     "Prepare requesting issuance of a payment document (CI-O084) for human confirmation",
	}, true, false, false, func(ctx context.Context, in *prepEmissaoIn) (*submissionOut, error) {
		req := in.Body
		if issues := ss.CheckPedidoEmissao(req); len(issues) > 0 {
			return nil, huma.Error422UnprocessableEntity(issues[0].Error())
		}
		raw, _ := json.MarshalIndent(req, "", "  ")
		summary := fmt.Sprintf("Pedir emissão documento de pagamento · âmbito %d (%s)", req.Ambito, ss.AmbitoLabel(req.Ambito))
		sub, err := s.addPrepared("CI-O084(PedirEmissaoPagamento)", summary, raw, func(ctx context.Context, c *ss.Client) (any, error) {
			return c.PedirEmissaoPagamento(ctx, req)
		})
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: sub}, nil
	})

	// 4. Prepare CI-O081 Cancelar Documento de Pagamento
	type prepCancelPagIn struct {
		Body struct {
			IdentificadorDocumento string `json:"identificadorDocumento" doc:"Payment document ID to cancel."`
			NISSRepresentado       string `json:"nissRepresentado,omitempty"`
		}
	}
	add(s, huma.Operation{
		OperationID: "prepare-cancelar-pagamento",
		Method:      http.MethodPost,
		Path:        "/v1/ss/prepare-cancelar-pagamento",
		Tags:        subTags,
		Summary:     "Prepare cancelling an unpaid payment document (CI-O081) for human confirmation",
	}, true, false, false, func(ctx context.Context, in *prepCancelPagIn) (*submissionOut, error) {
		id := strings.TrimSpace(in.Body.IdentificadorDocumento)
		if err := ss.ValidateDocumentID(id); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid identificadorDocumento: " + err.Error())
		}
		rep := strings.TrimSpace(in.Body.NISSRepresentado)
		if rep != "" {
			if err := ss.ValidateNISS(rep); err != nil {
				return nil, huma.Error422UnprocessableEntity("invalid nissRepresentado: " + err.Error())
			}
		}
		raw, _ := json.MarshalIndent(map[string]string{
			"identificadorDocumento": id,
			"nissRepresentado":       rep,
		}, "", "  ")
		summary := fmt.Sprintf("Cancelar documento de pagamento #%s", id)
		sub, err := s.addPrepared("CI-O081(CancelarDocumentoPagamento)", summary, raw, func(ctx context.Context, c *ss.Client) (any, error) {
			return c.CancelarDocumentoPagamento(ctx, id, rep)
		})
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: sub}, nil
	})

	// 5. Prepare QLF-O1051 Comunicar Vínculo
	type prepVinculoIn struct {
		Body ss.ComunicarVinculoRequest
	}
	add(s, huma.Operation{
		OperationID: "prepare-vinculo",
		Method:      http.MethodPost,
		Path:        "/v1/ss/prepare-vinculo",
		Tags:        subTags,
		Summary:     "Prepare registering a worker employment link (QLF-O1051) for human confirmation",
	}, true, false, false, func(ctx context.Context, in *prepVinculoIn) (*submissionOut, error) {
		req := in.Body
		if req.NISSEntidadeEmpregadora == 0 {
			if sessNISS, _ := s.hasSession(); sessNISS != "" {
				if ee, err := ss.ParseNISS(sessNISS); err == nil {
					req.NISSEntidadeEmpregadora = ee
				}
			}
		}
		if issues := ss.CheckVinculo(req); len(issues) > 0 {
			details := make([]error, len(issues))
			for i, iss := range issues {
				details[i] = &huma.ErrorDetail{Location: iss.Field, Message: iss.Error()}
			}
			return nil, huma.Error422UnprocessableEntity("worker link validation failed", details...)
		}
		raw, _ := json.MarshalIndent(req, "", "  ")
		summary := fmt.Sprintf("Comunicar vínculo trabalhador %d · início %s · base %.2f €", req.NISSTrabalhador, req.InicioContrato, req.RemuneracaoBase)
		sub, err := s.addPrepared("QLF-O1051(ComunicarVinculo)", summary, raw, func(ctx context.Context, c *ss.Client) (any, error) {
			if err := c.ComunicarVinculo(ctx, req); err != nil {
				return nil, err
			}
			return map[string]any{"accepted": true}, nil
		})
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: sub}, nil
	})

	// 6. Prepare ASCD-O113 Emitir Declaração de Situação Contributiva
	type prepSCIn struct {
		Body struct {
			NISSSolicitante string `json:"nissSolicitante,omitempty" doc:"Requester NISS (defaults to active session NISS)."`
			NISSSolicitado  string `json:"nissSolicitado" doc:"11-digit NISS for which a contributory situation certificate is requested."`
		}
	}
	add(s, huma.Operation{
		OperationID: "prepare-situacao-contributiva",
		Method:      http.MethodPost,
		Path:        "/v1/ss/prepare-situacao-contributiva",
		Tags:        subTags,
		Summary:     "Prepare requesting a contributory situation declaration/certificate (ASCD-O113) for human confirmation",
	}, true, false, false, func(ctx context.Context, in *prepSCIn) (*submissionOut, error) {
		sessNISS, _ := s.hasSession()
		sol, err := s.resolveNISSField("nissSolicitante", in.Body.NISSSolicitante, sessNISS)
		if err != nil {
			return nil, err
		}
		alvo := strings.TrimSpace(in.Body.NISSSolicitado)
		if err := ss.ValidateNISS(alvo); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid nissSolicitado: " + err.Error())
		}
		raw, _ := json.MarshalIndent(map[string]string{
			"nissSolicitante": sol,
			"nissSolicitado":  alvo,
		}, "", "  ")
		summary := fmt.Sprintf("Emitir declaração de situação contributiva · NISS %s", alvo)
		sub, err := s.addPrepared("ASCD-O113(SituacaoContributiva)", summary, raw, func(ctx context.Context, c *ss.Client) (any, error) {
			return c.SituacaoContributiva(ctx, sol, alvo)
		})
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: sub}, nil
	})

	// Reader status check
	type idIn struct {
		ID string `path:"id" json:"id" doc:"Submission preview ID returned by prepare-*."`
	}
	add(s, huma.Operation{
		OperationID: "get-submission",
		Method:      http.MethodGet,
		Path:        "/v1/submissions/{id}",
		Tags:        subTags,
		Summary:     "Check the status and Segurança Social response of a prepared submission",
	}, true, true, false, func(ctx context.Context, in *idIn) (*submissionOut, error) {
		e, err := s.submissions.get(in.ID)
		if err != nil {
			return nil, err
		}
		return &submissionOut{Body: e.Submission}, nil
	})

	// Raw payload inspection (reader or approver; never exposed on MCP)
	s.mux.Handle("GET /v1/submissions/{id}/payload", s.requireReader(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e, err := s.submissions.get(r.PathValue("id"))
		if err != nil {
			http.Error(w, "no such submission preview", http.StatusNotFound)
			return
		}
		if len(e.payload) == 0 {
			http.Error(w, "payload already cleared after transmission", http.StatusGone)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(e.payload)
	})))

	// Human-only confirmation (approver token ONLY, NEVER exposed via MCP)
	type confirmIn struct {
		ID     string `path:"id" json:"id" doc:"Submission preview ID returned by prepare-*."`
		SHA256 string `query:"sha256" doc:"Optional expected SHA-256 hex digest to bind confirmation to the exact inspected payload."`
	}
	add(s, huma.Operation{
		OperationID: "confirm-submission",
		Method:      http.MethodPost,
		Path:        "/v1/submissions/{id}/confirm",
		Tags:        subTags,
		Summary:     "Confirm and transmit a prepared submission to Segurança Social (approver token only)",
		Metadata:    map[string]any{approveMeta: true},
	}, false, false, true, func(ctx context.Context, in *confirmIn) (*submissionOut, error) {
		if s.appMode && in.SHA256 == "" {
			return nil, huma.Error409Conflict("submission sha256 query parameter is required in app mode")
		}
		client, entry, err := s.beginConfirm(in.ID, in.SHA256)
		if err != nil {
			return nil, err
		}
		s.sendWG.Add(1)
		defer s.sendWG.Done()
		// Detach from caller HTTP cancellation and server shutdown so an in-flight write
		// to Segurança Social finishes cleanly and never gets misclassified as a retryable failure.
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), submitTimeout)
		defer cancel()
		res, serr := entry.send(sendCtx, client)
		done := s.submissions.finish(in.ID, res, serr)
		return &submissionOut{Body: done}, nil
	})

	type deletedOut struct {
		Body struct {
			Deleted int `json:"deleted"`
		}
	}
	add(s, huma.Operation{
		OperationID: "cancel-submission",
		Method:      http.MethodDelete,
		Path:        "/v1/submissions/{id}",
		Tags:        subTags,
		Summary:     "Cancel or delete a prepared submission (approver token only)",
		Metadata:    map[string]any{approveMeta: true},
	}, false, false, false, func(ctx context.Context, in *idIn) (*deletedOut, error) {
		if err := s.submissions.remove(in.ID); err != nil {
			return nil, err
		}
		out := &deletedOut{}
		out.Body.Deleted = 1
		return out, nil
	})

	type clearIn struct {
		Completed bool `query:"completed" doc:"If true, clears completed (sent/failed) submissions; otherwise clears pending submissions."`
	}
	add(s, huma.Operation{
		OperationID: "clear-submissions",
		Method:      http.MethodDelete,
		Path:        "/v1/submissions",
		Tags:        subTags,
		Summary:     "Clear completed or pending submissions (approver token only)",
		Metadata:    map[string]any{approveMeta: true},
	}, false, false, false, func(ctx context.Context, in *clearIn) (*deletedOut, error) {
		out := &deletedOut{}
		if in.Completed {
			out.Body.Deleted = s.submissions.clearCompleted()
		} else {
			out.Body.Deleted = s.submissions.clearPending()
		}
		return out, nil
	})
}
