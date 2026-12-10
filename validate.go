package ss

import (
	"fmt"
	"math"
	"strings"
)

const (
	maxValidationIssues = 1000
	// MaxRemuneracoesBatch is the maximum number of remuneration entries accepted in one batch.
	MaxRemuneracoesBatch = 1000
	// MaxPermanentRemuneracoes is the maximum number of period entries in one QLF-O1083 update.
	MaxPermanentRemuneracoes = 1000
	// MaxPageSize is the maximum tam-pagina allowed by EEAOC paginated endpoints.
	MaxPageSize = 50
)

// CheckRemuneracoes validates an EEAO-O158 remuneration batch before submission.
// At most 1,000 issues are returned to keep memory bounded on malformed batches.
func CheckRemuneracoes(nissEE string, valores []ValorRemuneracaoAcerto) []Issue {
	var issues []Issue
	addIssue := func(iss Issue) bool {
		if len(issues) >= maxValidationIssues {
			return false
		}
		issues = append(issues, iss)
		return true
	}
	if err := ValidateNISS(nissEE); err != nil {
		addIssue(Issue{
			Code:    "SS-NISS-EE",
			Field:   "nissEE",
			Message: err.Error(),
		})
	}
	if len(valores) == 0 {
		addIssue(Issue{
			Code:    "SS-VALORES-EMPTY",
			Field:   "valores",
			Message: "at least one remuneration line is required",
		})
		return issues
	}
	if len(valores) > MaxRemuneracoesBatch {
		addIssue(Issue{
			Code:    "SS-VALORES-LIMIT",
			Field:   "valores",
			Message: fmt.Sprintf("at most %d remuneration lines are allowed per submission", MaxRemuneracoesBatch),
		})
		return issues
	}
	for i, v := range valores {
		if len(issues) >= maxValidationIssues {
			break
		}
		prefix := fmt.Sprintf("valores[%d]", i)
		if _, err := FormatNISS(v.NISSTrabalhador); err != nil {
			addIssue(Issue{
				Code:    "SS-NISS-TRAB",
				Field:   prefix + ".nissTrabalhador",
				Message: err.Error(),
			})
		}
		if err := ValidateYearMonth(v.AnoMes); err != nil {
			addIssue(Issue{
				Code:    "SS-ANOMES",
				Field:   prefix + ".anoMes",
				Message: err.Error(),
			})
		}
		if !ValidQualificacao(v.TipoQualificacao) {
			addIssue(Issue{
				Code:    "SS-QUALIFICACAO",
				Field:   prefix + ".tipoQualificacao",
				Message: "must be one of MOE, TCO, ARM, DPEE",
			})
		}
		if !ValidNaturezaRemuneracao(v.NaturezaRemuneracao) {
			addIssue(Issue{
				Code:    "SS-NATUREZA",
				Field:   prefix + ".naturezaRemuneracao",
				Message: "unknown EEAOC remuneration nature code",
			})
		}
		if math.IsNaN(v.Dias) || math.IsInf(v.Dias, 0) {
			addIssue(Issue{
				Code:    "SS-DIAS",
				Field:   prefix + ".dias",
				Message: "dias must be a finite number",
			})
		} else if v.Acerto == AcertoNao && (v.Dias < 0 || v.Dias > 31) {
			addIssue(Issue{
				Code:    "SS-DIAS",
				Field:   prefix + ".dias",
				Message: "dias must be between 0 and 31 for non-adjustment (NAO) entries",
			})
		} else if v.Acerto == AcertoSim && (v.Dias < -31 || v.Dias > 31) {
			addIssue(Issue{
				Code:    "SS-DIAS",
				Field:   prefix + ".dias",
				Message: "dias must be between -31 and 31 for adjustment (SIM) entries",
			})
		}
		if !isValidEuroAmount(v.Valor) {
			addIssue(Issue{
				Code:    "SS-VALOR",
				Field:   prefix + ".valor",
				Message: "valor must be a finite number with at most 2 decimal places",
			})
		} else if v.Acerto == AcertoNao && v.Valor < 0 {
			addIssue(Issue{
				Code:    "SS-VALOR",
				Field:   prefix + ".valor",
				Message: "valor must be non-negative for non-adjustment (NAO) entries",
			})
		}
		if !ValidAcerto(v.Acerto) {
			addIssue(Issue{
				Code:    "SS-ACERTO",
				Field:   prefix + ".acerto",
				Message: "acerto must be SIM or NAO",
			})
		}
		if s := string(v.NumeroPedido); s != "" {
			if !isValidJSONNonNegInt(s) {
				addIssue(Issue{
					Code:    "SS-NUMERO-PEDIDO",
					Field:   prefix + ".numeroPedido",
					Message: "numeroPedido must be a valid JSON unsigned integer without leading zeros or whitespace",
				})
			}
		}
	}
	return issues
}

// CheckPedidoEmissao validates a CI-O084 payment document issuance request.
func CheckPedidoEmissao(req PedidoEmissaoPagamentoRequest) []Issue {
	var issues []Issue
	if !ValidAmbito(req.Ambito) {
		issues = append(issues, Issue{
			Code:    "SS-AMBITO",
			Field:   "ambito",
			Message: "ambito must be a valid CI scope code between 11 and 20",
		})
	}
	if strings.TrimSpace(req.NISSRepresentado) != "" {
		if err := ValidateNISS(req.NISSRepresentado); err != nil {
			issues = append(issues, Issue{
				Code:    "SS-NISS-REPRESENTADO",
				Field:   "nissRepresentado",
				Message: err.Error(),
			})
		}
	}
	return issues
}

// CheckVinculo validates a QLF-O1051 worker admission request before submission.
func CheckVinculo(req ComunicarVinculoRequest) []Issue {
	var issues []Issue
	if _, err := FormatNISS(req.NISSEntidadeEmpregadora); err != nil {
		issues = append(issues, Issue{
			Code:    "SS-NISS-EE",
			Field:   "niss-entidade-empregadora",
			Message: err.Error(),
		})
	}
	if _, err := FormatNISS(req.NISSTrabalhador); err != nil {
		issues = append(issues, Issue{
			Code:    "SS-NISS-TRAB",
			Field:   "niss-trabalhador",
			Message: err.Error(),
		})
	}
	if err := ValidateISODate(req.DataNascimento); err != nil {
		issues = append(issues, Issue{
			Code:    "SS-DATA-NASCIMENTO",
			Field:   "data-nascimento",
			Message: err.Error(),
		})
	}
	if !ValidModalidadeContrato(req.ModalidadeContrato) {
		issues = append(issues, Issue{
			Code:    "SS-MODALIDADE",
			Field:   "modalidade-contrato",
			Message: "unknown QLF contract modality code",
		})
	}
	if !ValidPrestacaoTrabalho(req.PrestacaoTrabalho) {
		issues = append(issues, Issue{
			Code:    "SS-PRESTACAO",
			Field:   "prestacao-trabalho",
			Message: "prestacao-trabalho must be P, T, or A",
		})
	}
	startErr := ValidateISODate(req.InicioContrato)
	if startErr != nil {
		issues = append(issues, Issue{
			Code:    "SS-INICIO-CONTRATO",
			Field:   "inicio-contrato",
			Message: startErr.Error(),
		})
	}
	if req.FimContrato != "" {
		if err := ValidateISODate(req.FimContrato); err != nil {
			issues = append(issues, Issue{
				Code:    "SS-FIM-CONTRATO",
				Field:   "fim-contrato",
				Message: err.Error(),
			})
		} else if startErr == nil && req.FimContrato < req.InicioContrato {
			issues = append(issues, Issue{
				Code:    "SS-FIM-CONTRATO",
				Field:   "fim-contrato",
				Message: "fim-contrato cannot precede inicio-contrato",
			})
		}
	}
	if len(req.Profissao) != 5 || !isAllASCIIUnsignedDigits(req.Profissao) {
		issues = append(issues, Issue{
			Code:    "SS-PROFISSAO",
			Field:   "profissao",
			Message: "profissao must be a 5-digit CPP code without dots",
		})
	}
	if !isValidEuroAmount(req.RemuneracaoBase) || req.RemuneracaoBase < 0 {
		issues = append(issues, Issue{
			Code:    "SS-REMUNERACAO-BASE",
			Field:   "remuneracao-base",
			Message: "remuneracao-base must be a finite non-negative amount with at most 2 decimal places",
		})
	}
	checkOptNonNeg := func(field, code string, v *float64, euro bool) {
		if v == nil {
			return
		}
		if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || (euro && !isValidEuroAmount(*v)) {
			msg := field + " must be a finite non-negative number"
			if euro {
				msg += " with at most 2 decimal places"
			}
			issues = append(issues, Issue{
				Code:    code,
				Field:   field,
				Message: msg,
			})
		}
	}
	checkOptNonNeg("diuturnidades", "SS-DIUTURNIDADES", req.Diuturnidades, true)
	checkOptNonNeg("percentagem-trabalho", "SS-PERCENTAGEM", req.PercentagemTrabalho, false)
	if req.PercentagemTrabalho != nil && *req.PercentagemTrabalho > 100 {
		issues = append(issues, Issue{
			Code:    "SS-PERCENTAGEM",
			Field:   "percentagem-trabalho",
			Message: "percentagem-trabalho cannot exceed 100",
		})
	}
	checkOptNonNeg("horas-trabalho", "SS-HORAS", req.HorasTrabalho, false)
	checkOptNonNeg("dias-trabalho", "SS-DIAS-TRABALHO", req.DiasTrabalho, false)
	if req.NISSTrabalhadorSubstituir != 0 {
		if _, err := FormatNISS(req.NISSTrabalhadorSubstituir); err != nil {
			issues = append(issues, Issue{
				Code:    "SS-NISS-SUBSTITUIR",
				Field:   "niss-trabalhador-substituir",
				Message: err.Error(),
			})
		}
	}
	if req.LocalTrabalho <= 0 {
		issues = append(issues, Issue{
			Code:    "SS-LOCAL-TRABALHO",
			Field:   "local-trabalho",
			Message: "local-trabalho must be positive",
		})
	}
	if strings.TrimSpace(req.Enquadramento) == "" {
		issues = append(issues, Issue{
			Code:    "SS-ENQUADRAMENTO",
			Field:   "enquadramento",
			Message: "enquadramento is required",
		})
	}
	return issues
}

// CheckRemuneracoesPermanentes validates a QLF-O1083 permanent remuneration update.
// At most 1,000 issues are returned.
func CheckRemuneracoesPermanentes(req ComunicarRemuneracoesPermanentesRequest) []Issue {
	var issues []Issue
	addIssue := func(iss Issue) {
		if len(issues) < maxValidationIssues {
			issues = append(issues, iss)
		}
	}
	if _, err := FormatNISS(req.NISSEntidadeEmpregadora); err != nil {
		addIssue(Issue{
			Code:    "SS-NISS-EE",
			Field:   "niss-entidade-empregadora",
			Message: err.Error(),
		})
	}
	if _, err := FormatNISS(req.NISSTrabalhador); err != nil {
		addIssue(Issue{
			Code:    "SS-NISS-TRAB",
			Field:   "niss-trabalhador",
			Message: err.Error(),
		})
	}
	startErr := ValidateISODate(req.DataInicioPeriodo)
	if startErr != nil {
		addIssue(Issue{
			Code:    "SS-DATA-INICIO",
			Field:   "data-inicio-periodo",
			Message: startErr.Error(),
		})
	}
	if req.DataFimPeriodo != "" {
		if err := ValidateISODate(req.DataFimPeriodo); err != nil {
			addIssue(Issue{
				Code:    "SS-DATA-FIM",
				Field:   "data-fim-periodo",
				Message: err.Error(),
			})
		} else if startErr == nil && req.DataFimPeriodo < req.DataInicioPeriodo {
			addIssue(Issue{
				Code:    "SS-DATA-FIM",
				Field:   "data-fim-periodo",
				Message: "data-fim-periodo cannot precede data-inicio-periodo",
			})
		}
	}
	if strings.TrimSpace(req.TipoRemuneracao) == "" {
		addIssue(Issue{
			Code:    "SS-TIPO-REMUNERACAO",
			Field:   "tipo-remuneracao",
			Message: "tipo-remuneracao is required",
		})
	}
	if len(req.Remuneracoes) > MaxPermanentRemuneracoes {
		addIssue(Issue{
			Code:    "SS-REMUNERACOES-LIMIT",
			Field:   "remuneracoes",
			Message: fmt.Sprintf("at most %d permanent remuneration periods are allowed", MaxPermanentRemuneracoes),
		})
		return issues
	}
	for i, r := range req.Remuneracoes {
		if len(issues) >= maxValidationIssues {
			break
		}
		prefix := fmt.Sprintf("remuneracoes[%d]", i)
		rStartErr := ValidateISODate(r.DataInicioRemuneracao)
		if rStartErr != nil {
			addIssue(Issue{
				Code:    "SS-DATA-INICIO",
				Field:   prefix + ".data-inicio-remuneracao",
				Message: rStartErr.Error(),
			})
		}
		if r.DataFimRemuneracao != "" {
			if err := ValidateISODate(r.DataFimRemuneracao); err != nil {
				addIssue(Issue{
					Code:    "SS-DATA-FIM",
					Field:   prefix + ".data-fim-remuneracao",
					Message: err.Error(),
				})
			} else if rStartErr == nil && r.DataFimRemuneracao < r.DataInicioRemuneracao {
				addIssue(Issue{
					Code:    "SS-DATA-FIM",
					Field:   prefix + ".data-fim-remuneracao",
					Message: "data-fim-remuneracao cannot precede data-inicio-remuneracao",
				})
			}
		}
		if !isValidEuroAmount(r.ValorRemuneracao) || r.ValorRemuneracao < 0 {
			addIssue(Issue{
				Code:    "SS-VALOR",
				Field:   prefix + ".valor-remuneracao",
				Message: "valor-remuneracao must be a finite non-negative amount with at most 2 decimal places",
			})
		}
	}
	return issues
}

func isValidEuroAmount(v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e12 {
		return false
	}
	scaled := v * 100
	return math.Abs(scaled-math.Round(scaled)) <= 1e-6
}

func isValidJSONNonNegInt(s string) bool {
	if len(s) == 0 || len(s) > 18 || !isAllASCIIUnsignedDigits(s) {
		return false
	}
	if len(s) > 1 && s[0] == '0' {
		return false
	}
	return true
}

func isAllASCIIUnsignedDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
