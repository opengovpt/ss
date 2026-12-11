package ss_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/opengovpt/ss"
)

const (
	testEmployerNISS = "20000073112" // valid check digit (from official SS OpenAPI example)
	testWorkerNISS   = "11234567892" // valid check digit
)

func TestValidateNISS(t *testing.T) {
	valid := []string{
		testEmployerNISS,
		testWorkerNISS,
		"20000000001",
		" 20000073112 ",
	}
	for _, n := range valid {
		if err := ss.ValidateNISS(n); err != nil {
			t.Errorf("ValidateNISS(%q) unexpected error: %v", n, err)
		}
	}
	if !ss.IsEmployerNISS(testEmployerNISS) {
		t.Error("expected IsEmployerNISS true")
	}
	if !ss.IsWorkerNISS(testWorkerNISS) {
		t.Error("expected IsWorkerNISS true")
	}
	if ss.IsEmployerNISS(testWorkerNISS) || ss.IsWorkerNISS(testEmployerNISS) {
		t.Error("employer/worker prefix mismatch")
	}

	invalid := []string{
		"",
		"2000007311",   // too short
		"200000731120", // too long
		"20000073113",  // bad check digit
		"30000000005",  // invalid prefix
		"2000007311a",  // non-digit
	}
	for _, n := range invalid {
		if err := ss.ValidateNISS(n); err == nil {
			t.Errorf("ValidateNISS(%q) expected error, got nil", n)
		}
	}
}

func TestValidatePeriodsAndDates(t *testing.T) {
	if err := ss.ValidateYearMonth("202601"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"2026-01", "202613", "202600", "189912", "abcdef"} {
		if err := ss.ValidateYearMonth(bad); err == nil {
			t.Errorf("ValidateYearMonth(%q) should fail", bad)
		}
	}
	if err := ss.ValidateYear("2026"); err != nil {
		t.Fatal(err)
	}
	if err := ss.ValidateYear("26"); err == nil {
		t.Error("expected error for short year")
	}
	if err := ss.ValidateISODate("2026-02-28"); err != nil {
		t.Fatal(err)
	}
	if err := ss.ValidateISODate("2026-02-30"); err == nil {
		t.Error("expected error for impossible calendar date")
	}
}

func TestCheckRemuneracoes(t *testing.T) {
	workerNum, _ := ss.ParseNISS(testWorkerNISS)
	valid := []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     workerNum,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoTCO,
		NaturezaRemuneracao: "P",
		Dias:                30,
		Valor:               1515.00,
		Acerto:              ss.AcertoNao,
	}}
	if issues := ss.CheckRemuneracoes(testEmployerNISS, valid); len(issues) != 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}

	// Adjustment (SIM) allows negative delta.
	adj := []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     workerNum,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoMOE,
		NaturezaRemuneracao: "B",
		Dias:                -2,
		Valor:               -100.50,
		NumeroPedido:        json.Number("234567890102025"),
		Acerto:              ss.AcertoSim,
	}}
	if issues := ss.CheckRemuneracoes(testEmployerNISS, adj); len(issues) != 0 {
		t.Fatalf("unexpected adjustment issues: %v", issues)
	}

	// Non-adjustment rejects negative valor, bad codes, NaN.
	bad := []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     123,
		AnoMes:              "2026-01",
		TipoQualificacao:    "ZZZ",
		NaturezaRemuneracao: "Z",
		Dias:                math.NaN(),
		Valor:               -10,
		NumeroPedido:        json.Number("abc"),
		Acerto:              ss.AcertoNao,
	}}
	issues := ss.CheckRemuneracoes("bad", bad)
	if len(issues) < 7 {
		t.Fatalf("expected >=7 validation issues, got %d: %v", len(issues), issues)
	}
}

func TestCheckVinculoAndRemuneracoesPermanentes(t *testing.T) {
	ee, _ := ss.ParseNISS(testEmployerNISS)
	w, _ := ss.ParseNISS(testWorkerNISS)
	pct := 100.0
	req := ss.ComunicarVinculoRequest{
		NISSEntidadeEmpregadora: ee,
		NISSTrabalhador:         w,
		DataNascimento:          "1993-07-21",
		ModalidadeContrato:      "A",
		PrestacaoTrabalho:       ss.PrestacaoTeletrabalhoParcial,
		InicioContrato:          "2026-01-15",
		Profissao:               "25120",
		RemuneracaoBase:         2200.00,
		PercentagemTrabalho:     &pct,
		LocalTrabalho:           1,
		Enquadramento:           "REGE",
	}
	if issues := ss.CheckVinculo(req); len(issues) != 0 {
		t.Fatalf("unexpected vinculo issues: %v", issues)
	}
	req.FimContrato = "2025-12-31"
	req.Profissao = "251.2"
	if issues := ss.CheckVinculo(req); len(issues) != 2 {
		t.Fatalf("expected 2 issues, got %v", issues)
	}

	perm := ss.ComunicarRemuneracoesPermanentesRequest{
		NISSEntidadeEmpregadora: ee,
		NISSTrabalhador:         w,
		DataInicioPeriodo:       "2026-01-01",
		TipoRemuneracao:         "P",
		Remuneracoes: []ss.RemuneracaoPermanentePeriodo{
			{DataInicioRemuneracao: "2026-01-01", ValorRemuneracao: 2200.0},
		},
	}
	if issues := ss.CheckRemuneracoesPermanentes(perm); len(issues) != 0 {
		t.Fatalf("unexpected perm issues: %v", issues)
	}
}

func TestClientConfigSecurity(t *testing.T) {
	// Refuse non-HTTPS remote URL.
	_, err := ss.NewClient(ss.Config{
		BaseURL:  "http://app.seg-social.pt/ptss/rest",
		NISS:     testEmployerNISS,
		Password: "secret",
	})
	if err == nil {
		t.Fatal("expected error for non-HTTPS remote URL")
	}

	// Refuse both Basic and Bearer.
	_, err = ss.NewClient(ss.Config{
		Env:         ss.EnvQuality,
		NISS:        testEmployerNISS,
		Password:    "secret",
		BearerToken: "tok",
	})
	if err == nil {
		t.Fatal("expected error when both auth modes set")
	}

	// Refuse missing auth.
	_, err = ss.NewClient(ss.Config{Env: ss.EnvQuality})
	if err == nil {
		t.Fatal("expected error when no auth set")
	}
}

func TestClientEndpoints(t *testing.T) {
	wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte(testEmployerNISS+":supersecret"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != wantBasic {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/ascd/declaracao/situacao-contributiva":
			_, _ = w.Write([]byte(`{"caminho":"/ptss/fraw/download/123.pdf","situacaoContributivaRegularizada":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/eeaoc/avisos/"+testEmployerNISS:
			_, _ = w.Write([]byte(`[{"resumoAviso":"Prazo","descricaoAviso":"Confirmar até dia 20"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/eeaoc/valores-apurados/entidade-empregadora/"+testEmployerNISS+"/anual/2026":
			_, _ = w.Write([]byte(`{"dataAdesao":"2026-01-01","obrigacoesContributivas":[{"anoMes":"202601","totalTrabalhadores":2,"remuneracao":3000,"obrigacao":1042.5,"estado":"APURADO"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/eeaoc/valores-apurados/entidade-empregadora/"+testEmployerNISS+"/mensal/ano-mes/202601":
			_, _ = w.Write([]byte(`{"anoMes":"202601","totalTrabalhadores":2,"totalRemuneracao":3000,"totalContribuicao":1042.5,"totalReducao":0,"totalObrigacao":1042.5,"remuneracoes":[{"natureza":"P","remuneracao":3000}],"contribuicoes":[{"enquadramento":"Regime geral","contribuicao":1042.5}],"reducoes":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/eeaoc/valores-remuneracao/entidade-empregadora/v2/"+testEmployerNISS:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"comprovativoEntrega":"fe755ea3-a0f9-40f1-9479-ea7b1a63fa78"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/eeaoc/obrigacao-contributiva/entidade-empregadora/v2/"+testEmployerNISS+"/confirmar":
			// Test Swagger example variant using "message" instead of "mensagem".
			_, _ = w.Write([]byte(`{"codigo":"CONFIRMACAO_OK","message":"Confirmação efetuada com sucesso"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/ci/documento-pagamento/lista-valores-a-pagamento":
			_, _ = w.Write([]byte(`{"codigoResultado":"1","valorTotal":1042.5,"ambitos":[{"nome":"Contribuições - Entidade Empregadora","valorTotal":1042.5,"debitosAgrupadosList":[{"id":"11","descricao":"2026-01","valor":1042.5,"coimas":0,"custas":0,"juros":0,"total":1042.5}]}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/ci/documento-pagamento/consulta":
			_, _ = w.Write([]byte(`{"codigoResultado":"1","mensagem":"Sucesso","resultado":[{"niss":20000073112,"tipo":"Contribuições","subtipo":"Entidade Empregadora","descritivo":"202601","numeroDocumentoPagamento":60569111,"dataValidade":"2026-02-20","valor":1042.5,"referenciaDocumentoPagamento":{"pagamentoTesouraria":"S","pagamentoMultibanco":{"entidadeMultibanco":21056,"referenciaMultibanco":"999999999"}}}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/qlf/tco/vinculos/pedido":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/eeaoc/avisos/"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":403,"message":"Sem permissão"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"mensagem":"Não encontrado"}`))
		}
	}))
	defer srv.Close()

	c, err := ss.NewClient(ss.Config{
		BaseURL:  srv.URL,
		NISS:     testEmployerNISS,
		Password: "supersecret",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	sc, err := c.SituacaoContributiva(ctx, testEmployerNISS, testEmployerNISS)
	if err != nil || !sc.Regularizada {
		t.Fatalf("SituacaoContributiva: %v, %+v", err, sc)
	}

	avisos, err := c.Avisos(ctx, testEmployerNISS)
	if err != nil || len(avisos) != 1 {
		t.Fatalf("Avisos: %v, %+v", err, avisos)
	}

	anual, err := c.ValoresApuradosAnual(ctx, testEmployerNISS, "2026")
	if err != nil || len(anual.ObrigacoesContributivas) != 1 {
		t.Fatalf("ValoresApuradosAnual: %v, %+v", err, anual)
	}

	mensal, err := c.ValoresApuradosMensal(ctx, testEmployerNISS, "202601")
	if err != nil || mensal.TotalObrigacao != 1042.5 {
		t.Fatalf("ValoresApuradosMensal: %v, %+v", err, mensal)
	}
	msum := ss.SummarizeMonthly(mensal)
	if msum.EffectiveRatePct != 34.75 {
		t.Fatalf("unexpected effective rate: %+v", msum)
	}

	wNISS, _ := ss.ParseNISS(testWorkerNISS)
	envResp, err := c.EnviarRemuneracoes(ctx, testEmployerNISS, []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     wNISS,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoTCO,
		NaturezaRemuneracao: "P",
		Dias:                30,
		Valor:               1500,
		Acerto:              ss.AcertoNao,
	}})
	if err != nil || envResp.ComprovativoEntrega == "" {
		t.Fatalf("EnviarRemuneracoes: %v, %+v", err, envResp)
	}

	conf, err := c.ConfirmarObrigacao(ctx, testEmployerNISS)
	if err != nil || conf.Codigo != "CONFIRMACAO_OK" || conf.Mensagem == "" {
		t.Fatalf("ConfirmarObrigacao: %v, %+v", err, conf)
	}

	vap, err := c.ValoresAPagamento(ctx, "")
	if err != nil || vap.ValorTotal != 1042.5 {
		t.Fatalf("ValoresAPagamento: %v, %+v", err, vap)
	}

	docs, err := c.DocumentosPagamento(ctx, "")
	if err != nil || len(docs.Resultado) != 1 {
		t.Fatalf("DocumentosPagamento: %v, %+v", err, docs)
	}
	psum := ss.SummarizePayments(docs.Resultado)
	if psum.Count != 1 || psum.MultibancoCnt != 1 || psum.TotalValor != 1042.5 {
		t.Fatalf("unexpected payment summary: %+v", psum)
	}

	eeNISS, _ := ss.ParseNISS(testEmployerNISS)
	if err := c.ComunicarVinculo(ctx, ss.ComunicarVinculoRequest{
		NISSEntidadeEmpregadora: eeNISS,
		NISSTrabalhador:         wNISS,
		DataNascimento:          "1990-05-01",
		ModalidadeContrato:      "A",
		PrestacaoTrabalho:       ss.PrestacaoPresencial,
		InicioContrato:          "2026-01-01",
		Profissao:               "25120",
		RemuneracaoBase:         1500,
		LocalTrabalho:           1,
		Enquadramento:           "REGE",
	}); err != nil {
		t.Fatalf("ComunicarVinculo: %v", err)
	}

	// Verify APIError parsing & no credential leakage.
	_, err = c.Avisos(ctx, "20000000001")
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("unexpected API error: %v", err)
	}
}

func TestAdversarialRegressions(t *testing.T) {
	// B1: Verify official OCC / SS labels on all 16 EEAOC remuneration nature codes.
	wantLabels := map[string]string{
		"A": "Ajudas de custo e transportes",
		"B": "Prémios, bónus e outras prestações de caráter mensal",
		"C": "Comissões",
		"D": "Compensação por cessação do contrato de trabalho",
		"F": "Subsídio de férias",
		"H": "Honorários por acumulação",
		"I": "Compensação remuneratória do contrato intermitente",
		"M": "Subsídios de caráter regular mensal",
		"N": "Subsídio de Natal",
		"O": "Prémios, bónus e outras prestações de caráter não mensal",
		"P": "Remuneração base",
		"R": "Subsídio de refeição",
		"S": "Trabalho suplementar",
		"T": "Trabalho noturno",
		"X": "Subsídios de caráter regular não mensal",
		"2": "Remunerações referentes a férias pagas e não gozadas por cessação do contrato de trabalho",
	}
	for code, want := range wantLabels {
		if got := ss.NaturezaLabel(code); got != want {
			t.Errorf("NaturezaLabel(%q) = %q, want %q", code, got, want)
		}
	}

	// B3 & SF: >1000 lines, >2 decimals, leading-zero numeroPedido, >12-digit doc ID.
	wNISS, _ := ss.ParseNISS(testWorkerNISS)
	tooMany := make([]ss.ValorRemuneracaoAcerto, ss.MaxRemuneracoesBatch+1)
	if issues := ss.CheckRemuneracoes(testEmployerNISS, tooMany); len(issues) != 1 || issues[0].Code != "SS-VALORES-LIMIT" {
		t.Fatalf("expected SS-VALORES-LIMIT, got %v", issues)
	}
	badDec := []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     wNISS,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoTCO,
		NaturezaRemuneracao: "P",
		Dias:                30,
		Valor:               100.123,
		NumeroPedido:        json.Number("0123"),
		Acerto:              ss.AcertoNao,
	}}
	issues := ss.CheckRemuneracoes(testEmployerNISS, badDec)
	if len(issues) != 2 {
		t.Fatalf("expected 2 issues (precision + leading zero), got %v", issues)
	}
	if err := ss.ValidateDocumentID("1234567890123"); !errors.Is(err, ss.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for 13-digit ID, got %v", err)
	}

	// SF: 0-based Pedidos pagination, numeric PedidoResumo.numero, O170 "message",
	// CI HTTP 200 codigoResultado != "1", and HTTP 201 decode error -> ErrUnknownOutcome.
	var gotPage string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/eeaoc/pedido/entidade-empregadora/") && strings.HasSuffix(r.URL.Path, "/motivos"):
			_, _ = w.Write([]byte(`[{"codigoMotivo":"M1","nomeMotivo":"Judicial","descricaoGeralMotivo":"Sentença","numDocumentosAnexar":1,"campos":[],"listaTrabalhadoresAnoMesesNaturezas":[{"nissTrabalhador":11234567892,"anoMes":"202601","natureza":"P"}]}]`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/eeaoc/pedido/entidade-empregadora/"):
			gotPage = r.URL.Query().Get("num-pagina")
			_, _ = w.Write([]byte(`[{"dataSubmissao":"2026-01-10","motivo":"M1","numero":98765,"estado":"PENDENTE"}]`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/comprovativo-confirmacao"):
			_, _ = w.Write([]byte(`{"message":"OK via message","identificadorFicheiro":"abc.pdf"}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/ci/documento-pagamento/"):
			_, _ = w.Write([]byte(`{"codigoResultado":"17","mensagem":"Documento inválido para cancelamento"}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/eeaoc/valores-remuneracao/entidade-empregadora/v2/"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`not-valid-json`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := ss.NewClient(ss.Config{BaseURL: srv.URL, NISS: testEmployerNISS, Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	pedidos, err := c.Pedidos(ctx, testEmployerNISS, 0, 20)
	if err != nil || gotPage != "0" || len(pedidos) != 1 || pedidos[0].Numero != "98765" {
		t.Fatalf("Pedidos failed: page=%q pedidos=%+v err=%v", gotPage, pedidos, err)
	}
	if _, err := c.Pedidos(ctx, testEmployerNISS, 0, 51); !errors.Is(err, ss.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for size=51, got %v", err)
	}
	motivos, err := c.MotivosPedido(ctx, testEmployerNISS)
	if err != nil || len(motivos) != 1 || len(motivos[0].ListaTrabalhadoresAnoMesesNaturezas) != 1 {
		t.Fatalf("MotivosPedido failed: %+v err=%v", motivos, err)
	}
	comp, err := c.ComprovativoConfirmacao(ctx, testEmployerNISS, "202601")
	if err != nil || comp.Mensagem != "OK via message" {
		t.Fatalf("ComprovativoConfirmacao failed: %+v err=%v", comp, err)
	}
	if _, err := c.CancelarDocumentoPagamento(ctx, "60569111", ""); err == nil {
		t.Fatal("expected CI HTTP 200 codigoResultado=17 to return error")
	}
	_, err = c.EnviarRemuneracoes(ctx, testEmployerNISS, []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     wNISS,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoTCO,
		NaturezaRemuneracao: "P",
		Dias:                30,
		Valor:               1000,
		Acerto:              ss.AcertoNao,
	}})
	if !errors.Is(err, ss.ErrUnknownOutcome) {
		t.Fatalf("expected ErrUnknownOutcome on HTTP 201 decode error, got %v", err)
	}
}

func TestRound2HardeningFixes(t *testing.T) {
	// SF3: Empty codigoResultado on HTTP 200 CI response must return ErrUnknownOutcome (not nil).
	// Nit: Custom HTTPClient with CheckRedirect == nil must still refuse redirects.
	// Nit: CriarPedidoResponse accepts numeric numeroPedido; CriarPedido validates NISSEntrega;
	// ConsultarRemuneracoesPermanentes rejects negative pagination.
	redirectHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/ci/documento-pagamento/consulta":
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/ci/documento-pagamento/"):
			_, _ = w.Write([]byte(`{"codigoResultado":"","mensagem":""}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/eeaoc/pedido/entidade-empregadora/"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"numeroPedido":54321,"dataExpiracao":"2026-03-01"}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/eeaoc/avisos/"):
			redirectHits++
			http.Redirect(w, r, "/redirected", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	customHC := &http.Client{Timeout: 5 * time.Second}
	c, err := ss.NewClient(ss.Config{
		BaseURL:    srv.URL,
		NISS:       testEmployerNISS,
		Password:   "p",
		HTTPClient: customHC,
	})
	if err != nil {
		t.Fatal(err)
	}
	if customHC.CheckRedirect != nil {
		t.Fatal("NewClient must not mutate caller's HTTPClient in place")
	}

	ctx := context.Background()
	if _, err := c.DocumentosPagamento(ctx, ""); !errors.Is(err, ss.ErrUnknownOutcome) {
		t.Fatalf("empty CI JSON {} must return ErrUnknownOutcome, got %v", err)
	}
	if _, err := c.CancelarDocumentoPagamento(ctx, "60569111", ""); !errors.Is(err, ss.ErrUnknownOutcome) {
		t.Fatalf("empty codigoResultado on cancel must return ErrUnknownOutcome, got %v", err)
	}
	// Custom HTTPClient without CheckRedirect must refuse 302 redirect (no auto-follow).
	if _, err := c.Avisos(ctx, testEmployerNISS); err == nil {
		t.Fatal("expected 302 redirect to fail rather than follow")
	} else if redirectHits != 1 {
		t.Fatalf("expected 1 hit (no redirect follow), got %d", redirectHits)
	}
	// Numeric numeroPedido in CriarPedidoResponse decodes cleanly.
	cr, err := c.CriarPedido(ctx, testEmployerNISS, ss.CriarPedidoRequest{CodigoMotivo: "M01"})
	if err != nil || cr.NumeroPedido != "54321" {
		t.Fatalf("CriarPedido numeric numeroPedido failed: %+v err=%v", cr, err)
	}
	// Invalid optional NISSEntrega rejected.
	if _, err := c.CriarPedido(ctx, testEmployerNISS, ss.CriarPedidoRequest{NISSEntrega: 123, CodigoMotivo: "M01"}); !errors.Is(err, ss.ErrInvalidInput) {
		t.Fatalf("invalid NISSEntrega want ErrInvalidInput, got %v", err)
	}
	// Negative pagination in ConsultarRemuneracoesPermanentes rejected.
	eeNISS, _ := ss.ParseNISS(testEmployerNISS)
	if _, err := c.ConsultarRemuneracoesPermanentes(ctx, ss.ConsultarRemuneracoesPermanentesRequest{
		NISSEntidadeEmpregadora: eeNISS,
		NumeroPagina:            -1,
	}); !errors.Is(err, ss.ErrInvalidInput) {
		t.Fatalf("negative numeroPagina want ErrInvalidInput, got %v", err)
	}
	if _, err := c.ConsultarRemuneracoesPermanentes(ctx, ss.ConsultarRemuneracoesPermanentesRequest{
		NISSEntidadeEmpregadora: eeNISS,
		NumeroRegistos:          -5,
	}); !errors.Is(err, ss.ErrInvalidInput) {
		t.Fatalf("negative numeroRegistos want ErrInvalidInput, got %v", err)
	}
	// Nit: isValidEuroAmount caps at 1e8.
	wNISS, _ := ss.ParseNISS(testWorkerNISS)
	overCap := []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     wNISS,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoTCO,
		NaturezaRemuneracao: "P",
		Dias:                30,
		Valor:               2e8,
		Acerto:              ss.AcertoNao,
	}}
	if issues := ss.CheckRemuneracoes(testEmployerNISS, overCap); len(issues) == 0 {
		t.Fatal("expected >1e8 euro amount to fail validation")
	}
}
