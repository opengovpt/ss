package main

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/opengovpt/ss"
)

func (s *service) resolveNISSEE(given, fallback string) (string, error) {
	v := strings.TrimSpace(given)
	if v == "" {
		v = strings.TrimSpace(fallback)
	}
	if err := ss.ValidateNISS(v); err != nil {
		return "", huma.Error422UnprocessableEntity("invalid nissEE: " + err.Error())
	}
	return v, nil
}

func (s *service) registerRoutes() {
	offlineTags := []string{"Offline Validation"}
	sccTags := []string{"EEAOC (Simplificação Ciclo Contributivo)"}
	ciTags := []string{"CI (Conta Corrente e Pagamentos)"}
	ascdTags := []string{"ASCD (Situação Contributiva)"}
	qlfTags := []string{"QLF (Vínculos e Remunerações Permanentes)"}

	// ---- Offline validation tools (no SS session required) ----

	type validateNISSIn struct {
		Body struct {
			NISS string `json:"niss" doc:"11-digit Portuguese Segurança Social NISS to validate."`
		}
	}
	type validateNISSOut struct {
		Body struct {
			Valid   bool   `json:"valid"`
			Kind    string `json:"kind,omitempty" doc:"entity (prefix 2) or individual (prefix 1)"`
			Message string `json:"message,omitempty"`
		}
	}
	add(s, huma.Operation{
		OperationID: "validate-niss",
		Method:      http.MethodPost,
		Path:        "/v1/ss/validate-niss",
		Tags:        offlineTags,
		Summary:     "Validate a Portuguese 11-digit NISS check digit offline",
	}, true, true, false, func(ctx context.Context, in *validateNISSIn) (*validateNISSOut, error) {
		out := &validateNISSOut{}
		if err := ss.ValidateNISS(in.Body.NISS); err != nil {
			out.Body.Valid = false
			out.Body.Message = err.Error()
			return out, nil
		}
		out.Body.Valid = true
		if ss.IsEmployerNISS(in.Body.NISS) {
			out.Body.Kind = "entity"
		} else {
			out.Body.Kind = "individual"
		}
		return out, nil
	})

	type validateRemIn struct {
		Body struct {
			NISSEE  string                      `json:"nissEE" doc:"11-digit employer NISS."`
			Valores []ss.ValorRemuneracaoAcerto `json:"valores" doc:"SCC v2 remuneration lines to validate."`
		}
	}
	type validateRemOut struct {
		Body struct {
			Valid  bool       `json:"valid"`
			Issues []ss.Issue `json:"issues"`
		}
	}
	add(s, huma.Operation{
		OperationID: "validate-remuneracoes",
		Method:      http.MethodPost,
		Path:        "/v1/ss/validate-remuneracoes",
		Tags:        offlineTags,
		Summary:     "Validate an EEAO-O158 remuneration batch offline before staging",
	}, true, true, false, func(ctx context.Context, in *validateRemIn) (*validateRemOut, error) {
		issues := ss.CheckRemuneracoes(in.Body.NISSEE, in.Body.Valores)
		if issues == nil {
			issues = []ss.Issue{}
		}
		out := &validateRemOut{}
		out.Body.Valid = len(issues) == 0
		out.Body.Issues = issues
		return out, nil
	})

	type codeTablesOut struct {
		Body struct {
			Qualificacoes []string          `json:"qualificacoes"`
			Naturezas     map[string]string `json:"naturezas"`
			Acertos       []string          `json:"acertos"`
			Ambitos       map[int64]string  `json:"ambitos"`
		}
	}
	add(s, huma.Operation{
		OperationID: "code-tables",
		Method:      http.MethodGet,
		Path:        "/v1/ss/codes",
		Tags:        offlineTags,
		Summary:     "Return official Segurança Social PSi code tables (naturezas, qualificações, âmbitos)",
	}, true, true, false, func(ctx context.Context, _ *struct{}) (*codeTablesOut, error) {
		out := &codeTablesOut{}
		out.Body.Qualificacoes = []string{ss.QualificacaoTCO, ss.QualificacaoMOE, ss.QualificacaoARM, ss.QualificacaoDPEE}
		out.Body.Acertos = []string{ss.AcertoNao, ss.AcertoSim}
		out.Body.Naturezas = map[string]string{}
		for _, k := range []string{"A", "B", "C", "D", "F", "H", "I", "M", "N", "O", "P", "R", "S", "T", "X", "2"} {
			out.Body.Naturezas[k] = ss.NaturezaLabel(k)
		}
		out.Body.Ambitos = map[int64]string{}
		for a := int64(11); a <= 20; a++ {
			out.Body.Ambitos[a] = ss.AmbitoLabel(a)
		}
		return out, nil
	})

	// ---- ASCD ----

	type scIn struct {
		Body struct {
			NISSSolicitante string `json:"nissSolicitante,omitempty" doc:"Requester NISS (defaults to active session NISS)."`
			NISSSolicitado  string `json:"nissSolicitado" doc:"11-digit NISS whose contributory situation is checked."`
		}
	}
	type scOut struct {
		Body ss.SituacaoContributivaResponse
	}
	add(s, huma.Operation{
		OperationID: "check-situacao-contributiva",
		Method:      http.MethodPost,
		Path:        "/v1/ss/situacao-contributiva",
		Tags:        ascdTags,
		Summary:     "Check whether a taxpayer's contributory situation is regularized (ASCD-O113)",
	}, true, true, true, func(ctx context.Context, in *scIn) (*scOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		sol, err := s.resolveNISSEE(in.Body.NISSSolicitante, sessNISS)
		if err != nil {
			return nil, err
		}
		if err := ss.ValidateNISS(in.Body.NISSSolicitado); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid nissSolicitado: " + err.Error())
		}
		res, err := c.SituacaoContributiva(ctx, sol, in.Body.NISSSolicitado)
		if err != nil {
			return nil, err
		}
		return &scOut{Body: *res}, nil
	})

	// ---- EEAOC Reads ----

	type nissQueryIn struct {
		NISSEE string `query:"nissEE" json:"nissEE,omitempty" doc:"Employer NISS (defaults to active session NISS)."`
	}
	type avisosOut struct {
		Body struct {
			Avisos []ss.Aviso `json:"avisos"`
		}
	}
	add(s, huma.Operation{
		OperationID: "list-avisos",
		Method:      http.MethodGet,
		Path:        "/v1/ss/avisos",
		Tags:        sccTags,
		Summary:     "List active employer notices under the Simplified Contributory Cycle (EEAO-O083)",
	}, true, true, true, func(ctx context.Context, in *nissQueryIn) (*avisosOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		list, err := c.Avisos(ctx, ee)
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []ss.Aviso{}
		}
		out := &avisosOut{}
		out.Body.Avisos = list
		return out, nil
	})

	type anualIn struct {
		NISSEE string `query:"nissEE" json:"nissEE,omitempty" doc:"Employer NISS (defaults to active session NISS)."`
		Ano    string `query:"ano" json:"ano" doc:"4-digit year (e.g. 2026)."`
	}
	type anualOut struct {
		Body ss.ValoresApuradosAnual
	}
	add(s, huma.Operation{
		OperationID: "get-valores-apurados-anual",
		Method:      http.MethodGet,
		Path:        "/v1/ss/valores-apurados/anual",
		Tags:        sccTags,
		Summary:     "Get annual assessed contributory obligations (EEAO-O027)",
	}, true, true, true, func(ctx context.Context, in *anualIn) (*anualOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		if err := ss.ValidateYear(in.Ano); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		res, err := c.ValoresApuradosAnual(ctx, ee, in.Ano)
		if err != nil {
			return nil, err
		}
		return &anualOut{Body: *res}, nil
	})

	type mensalIn struct {
		NISSEE string `query:"nissEE" json:"nissEE,omitempty" doc:"Employer NISS (defaults to active session NISS)."`
		AnoMes string `query:"anoMes" json:"anoMes" doc:"6-digit YYYYMM period (e.g. 202601)."`
	}
	type mensalOut struct {
		Body struct {
			Valores ss.ValoresApuradosMensal `json:"valores"`
			Summary ss.MonthlySummary        `json:"summary"`
		}
	}
	add(s, huma.Operation{
		OperationID: "get-valores-apurados-mensal",
		Method:      http.MethodGet,
		Path:        "/v1/ss/valores-apurados/mensal",
		Tags:        sccTags,
		Summary:     "Get monthly assessed values and summary for an employer (EEAO-O028)",
	}, true, true, true, func(ctx context.Context, in *mensalIn) (*mensalOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		if err := ss.ValidateYearMonth(in.AnoMes); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		res, err := c.ValoresApuradosMensal(ctx, ee, in.AnoMes)
		if err != nil {
			return nil, err
		}
		out := &mensalOut{}
		out.Body.Valores = *res
		out.Body.Summary = ss.SummarizeMonthly(res)
		return out, nil
	})

	type trabIn struct {
		NISSEE          string `query:"nissEE" json:"nissEE,omitempty"`
		AnoMes          string `query:"anoMes" json:"anoMes" doc:"YYYYMM period."`
		NISSTrabalhador string `query:"nissTrabalhador" json:"nissTrabalhador" doc:"11-digit worker NISS."`
	}
	type trabOut struct {
		Body ss.ValoresApuradosTrabalhador
	}
	add(s, huma.Operation{
		OperationID: "get-valores-apurados-trabalhador",
		Method:      http.MethodGet,
		Path:        "/v1/ss/valores-apurados/trabalhador",
		Tags:        sccTags,
		Summary:     "Get monthly assessed values for one worker (EEAO-O029)",
	}, true, true, true, func(ctx context.Context, in *trabIn) (*trabOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		if err := ss.ValidateYearMonth(in.AnoMes); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if err := ss.ValidateNISS(in.NISSTrabalhador); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid nissTrabalhador: " + err.Error())
		}
		res, err := c.ValoresApuradosTrabalhador(ctx, ee, in.AnoMes, in.NISSTrabalhador)
		if err != nil {
			return nil, err
		}
		return &trabOut{Body: *res}, nil
	})

	type trabsPageIn struct {
		NISSEE string `query:"nissEE" json:"nissEE,omitempty"`
		AnoMes string `query:"anoMes" json:"anoMes" doc:"YYYYMM period."`
		Page   int    `query:"page" json:"page,omitempty"`
		Size   int    `query:"size" json:"size,omitempty"`
	}
	type trabsPageOut struct {
		Body ss.ValoresApuradosTrabalhadoresPage
	}
	add(s, huma.Operation{
		OperationID: "list-valores-apurados-trabalhadores",
		Method:      http.MethodGet,
		Path:        "/v1/ss/valores-apurados/trabalhadores",
		Tags:        sccTags,
		Summary:     "List paginated monthly assessed values per worker (EEAO-O176)",
	}, true, true, true, func(ctx context.Context, in *trabsPageIn) (*trabsPageOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		if err := ss.ValidateYearMonth(in.AnoMes); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		res, err := c.ValoresApuradosTrabalhadores(ctx, ee, in.AnoMes, in.Page, in.Size)
		if err != nil {
			return nil, err
		}
		return &trabsPageOut{Body: *res}, nil
	})

	type compIn struct {
		NISSEE                   string `query:"nissEE" json:"nissEE,omitempty"`
		PeriodoInicial           string `query:"periodoInicial" json:"periodoInicial,omitempty" doc:"YYYY-MM-DD"`
		PeriodoFinal             string `query:"periodoFinal" json:"periodoFinal,omitempty" doc:"YYYY-MM-DD"`
		IdentificacaoComunicacao string `query:"identificacaoComunicacao" json:"identificacaoComunicacao,omitempty"`
	}
	type compOut struct {
		Body struct {
			Comprovativos []ss.ComprovativoEntrega `json:"comprovativos"`
		}
	}
	add(s, huma.Operation{
		OperationID: "list-comprovativos-entrega",
		Method:      http.MethodGet,
		Path:        "/v1/ss/comprovativos-entrega",
		Tags:        sccTags,
		Summary:     "List remuneration submission delivery receipts (EEAO-O006)",
	}, true, true, true, func(ctx context.Context, in *compIn) (*compOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		list, err := c.ComprovativosEntrega(ctx, ee, ss.ComprovativosFilter{
			PeriodoInicial:           in.PeriodoInicial,
			PeriodoFinal:             in.PeriodoFinal,
			IdentificacaoComunicacao: in.IdentificacaoComunicacao,
		})
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []ss.ComprovativoEntrega{}
		}
		out := &compOut{}
		out.Body.Comprovativos = list
		return out, nil
	})

	type alertasIn struct {
		NISSEE          string `query:"nissEE" json:"nissEE,omitempty"`
		Comprovativo    string `query:"comprovativo" json:"comprovativo,omitempty"`
		NISSTrabalhador string `query:"nissTrabalhador" json:"nissTrabalhador,omitempty"`
		AnoMesInicio    string `query:"anoMesInicio" json:"anoMesInicio,omitempty"`
		AnoMesFim       string `query:"anoMesFim" json:"anoMesFim,omitempty"`
	}
	type alertasOut struct {
		Body struct {
			Alertas []ss.AlertaValorComunicado `json:"alertas"`
		}
	}
	add(s, huma.Operation{
		OperationID: "list-alertas",
		Method:      http.MethodGet,
		Path:        "/v1/ss/alertas",
		Tags:        sccTags,
		Summary:     "List validation alerts on communicated remuneration values (EEAO-O162)",
	}, true, true, true, func(ctx context.Context, in *alertasIn) (*alertasOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		ee, err := s.resolveNISSEE(in.NISSEE, sessNISS)
		if err != nil {
			return nil, err
		}
		list, err := c.Alertas(ctx, ee, ss.AlertasFilter{
			Comprovativo:    in.Comprovativo,
			NISSTrabalhador: in.NISSTrabalhador,
			AnoMesInicio:    in.AnoMesInicio,
			AnoMesFim:       in.AnoMesFim,
		})
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []ss.AlertaValorComunicado{}
		}
		out := &alertasOut{}
		out.Body.Alertas = list
		return out, nil
	})

	// ---- CI (Conta Corrente & Pagamentos) Reads ----

	type nissRepIn struct {
		NISSRepresentado string `query:"nissRepresentado" json:"nissRepresentado,omitempty" doc:"Optional represented entity NISS (11 digits)."`
	}
	type vapOut struct {
		Body ss.ValoresAPagamentoResponse
	}
	add(s, huma.Operation{
		OperationID: "get-valores-a-pagamento",
		Method:      http.MethodGet,
		Path:        "/v1/ss/conta-corrente/valores-a-pagamento",
		Tags:        ciTags,
		Summary:     "List amounts due to Segurança Social grouped by scope (CI-O148)",
	}, true, true, true, func(ctx context.Context, in *nissRepIn) (*vapOut, error) {
		c, _, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		res, err := c.ValoresAPagamento(ctx, in.NISSRepresentado)
		if err != nil {
			return nil, err
		}
		return &vapOut{Body: *res}, nil
	})

	type docsPagOut struct {
		Body struct {
			Response ss.ConsultaDocumentosPagamentoResponse `json:"response"`
			Summary  ss.PaymentSummary                      `json:"summary"`
		}
	}
	add(s, huma.Operation{
		OperationID: "list-documentos-pagamento",
		Method:      http.MethodGet,
		Path:        "/v1/ss/conta-corrente/documentos-pagamento",
		Tags:        ciTags,
		Summary:     "List issued payment documents and Multibanco/IBAN references (CI-O082)",
	}, true, true, true, func(ctx context.Context, in *nissRepIn) (*docsPagOut, error) {
		c, _, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		res, err := c.DocumentosPagamento(ctx, in.NISSRepresentado)
		if err != nil {
			return nil, err
		}
		out := &docsPagOut{}
		out.Body.Response = *res
		out.Body.Summary = ss.SummarizePayments(res.Resultado)
		return out, nil
	})

	type compPagIn struct {
		Ano              string `query:"ano" json:"ano" doc:"4-digit payment year (e.g. 2026)."`
		NISSRepresentado string `query:"nissRepresentado" json:"nissRepresentado,omitempty"`
	}
	type compPagOut struct {
		Body ss.ConsultaComprovativosPagamentoResponse
	}
	add(s, huma.Operation{
		OperationID: "list-comprovativos-pagamento",
		Method:      http.MethodGet,
		Path:        "/v1/ss/conta-corrente/comprovativos-pagamento",
		Tags:        ciTags,
		Summary:     "List payment receipts for a given year (CI-O080)",
	}, true, true, true, func(ctx context.Context, in *compPagIn) (*compPagOut, error) {
		c, _, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		if err := ss.ValidateYear(in.Ano); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		res, err := c.ComprovativosPagamento(ctx, in.Ano, in.NISSRepresentado)
		if err != nil {
			return nil, err
		}
		return &compPagOut{Body: *res}, nil
	})

	// ---- QLF Read ----

	type remPermIn struct {
		Body ss.ConsultarRemuneracoesPermanentesRequest
	}
	type remPermOut struct {
		Body ss.RemuneracoesPermanentesResponse
	}
	add(s, huma.Operation{
		OperationID: "list-remuneracoes-permanentes",
		Method:      http.MethodPost,
		Path:        "/v1/ss/remuneracoes-permanentes",
		Tags:        qlfTags,
		Summary:     "Query permanent remunerations declared for workers (QLF-O1081)",
	}, true, true, true, func(ctx context.Context, in *remPermIn) (*remPermOut, error) {
		c, sessNISS, err := s.activeClient()
		if err != nil {
			return nil, err
		}
		req := in.Body
		if req.NISSEntidadeEmpregadora == 0 && sessNISS != "" {
			if ee, perr := ss.ParseNISS(sessNISS); perr == nil {
				req.NISSEntidadeEmpregadora = ee
			}
		}
		res, err := c.ConsultarRemuneracoesPermanentes(ctx, req)
		if err != nil {
			return nil, err
		}
		return &remPermOut{Body: *res}, nil
	})
}
