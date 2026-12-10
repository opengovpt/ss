package ss

import "math"

// MonthlySummary provides a concise accounting summary of a monthly EEAOC assessment.
type MonthlySummary struct {
	AnoMes             string  `json:"anoMes"`
	TotalTrabalhadores int     `json:"totalTrabalhadores"`
	TotalRemuneracao   float64 `json:"totalRemuneracao"`
	TotalContribuicao  float64 `json:"totalContribuicao"`
	TotalReducao       float64 `json:"totalReducao"`
	TotalObrigacao     float64 `json:"totalObrigacao"`
	EffectiveRatePct   float64 `json:"effectiveRatePct"`
}

// SummarizeMonthly computes a MonthlySummary from an EEAO-O028 response.
func SummarizeMonthly(m *ValoresApuradosMensal) MonthlySummary {
	if m == nil {
		return MonthlySummary{}
	}
	var rate float64
	if m.TotalRemuneracao > 0 {
		rate = math.Round((m.TotalObrigacao/m.TotalRemuneracao)*10000) / 100
	}
	return MonthlySummary{
		AnoMes:             m.AnoMes,
		TotalTrabalhadores: m.TotalTrabalhadores,
		TotalRemuneracao:   m.TotalRemuneracao,
		TotalContribuicao:  m.TotalContribuicao,
		TotalReducao:       m.TotalReducao,
		TotalObrigacao:     m.TotalObrigacao,
		EffectiveRatePct:   rate,
	}
}

// PaymentSummary aggregates active payment documents from CI-O082.
type PaymentSummary struct {
	Count         int     `json:"count"`
	TotalValor    float64 `json:"totalValor"`
	EarliestDue   string  `json:"earliestDue,omitempty"`
	MultibancoCnt int     `json:"multibancoCount"`
}

// SummarizePayments summarizes a list of CI payment documents.
func SummarizePayments(docs []DocumentoPagamento) PaymentSummary {
	var sum PaymentSummary
	sum.Count = len(docs)
	var cents int64
	for _, d := range docs {
		cents += int64(math.Round(d.Valor * 100))
		if d.DataValidade != "" && (sum.EarliestDue == "" || d.DataValidade < sum.EarliestDue) {
			sum.EarliestDue = d.DataValidade
		}
		if d.Referencia.Multibanco != nil && d.Referencia.Multibanco.ReferenciaMultibanco != "" {
			sum.MultibancoCnt++
		}
	}
	sum.TotalValor = float64(cents) / 100
	return sum
}
