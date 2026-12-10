package ss

// Qualification types (EEAOC tipoQualificacao).
const (
	QualificacaoMOE  = "MOE"  // Membros de Órgãos Estatutários
	QualificacaoTCO  = "TCO"  // Trabalhadores por Conta de Outrem
	QualificacaoARM  = "ARM"  // Acumulação / Regimes especiais (armadores / pescadores)
	QualificacaoDPEE = "DPEE" // Dirigentes / Pessoal equiparado EE
)

var validQualificacoes = map[string]bool{
	QualificacaoMOE:  true,
	QualificacaoTCO:  true,
	QualificacaoARM:  true,
	QualificacaoDPEE: true,
}

// ValidQualificacao reports whether q is an allowed EEAOC tipoQualificacao code.
func ValidQualificacao(q string) bool {
	return validQualificacoes[q]
}

// Acerto modes for EEAOC v2 remuneration reporting (EEAO-O158).
const (
	AcertoSim = "SIM" // Modelo aditivo (acerto)
	AcertoNao = "NAO" // Modelo substitutivo (totalidade)
)

// ValidAcerto reports whether a is "SIM" or "NAO".
func ValidAcerto(a string) bool {
	return a == AcertoSim || a == AcertoNao
}

// Remuneration nature codes from the EEAOC OpenAPI specification with official
// Portuguese Segurança Social / OCC Declaração de Remunerações descriptions.
var naturezaLabels = map[string]string{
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

// ValidNaturezaRemuneracao reports whether code is an official EEAOC naturezaRemuneracao.
func ValidNaturezaRemuneracao(code string) bool {
	_, ok := naturezaLabels[code]
	return ok
}

// NaturezaLabel returns the Portuguese description for a remuneration nature code.
func NaturezaLabel(code string) string {
	return naturezaLabels[code]
}

// Payment document scopes (CI-O084 PedidoEmissaoBodyVO.ambito).
const (
	AmbitoEntidadeEmpregadora     int64 = 11 // Contribuições - Entidade Empregadora
	AmbitoTrabalhadorIndependente int64 = 12 // Contribuições - Trabalhador Independente
	AmbitoSeguroSocialVoluntario  int64 = 13 // Contribuições - Seguro Social Voluntário
	AmbitoProdutorAgricolaAcores  int64 = 14 // Contribuições - Produtor Agrícola dos Açores
	AmbitoServicoDomestico        int64 = 15 // Contribuições - Serviço Doméstico
	AmbitoEntidadeContratante     int64 = 16 // Contribuições - Entidade Contratante
	AmbitoContraordenacoes        int64 = 17 // Contraordenações
	AmbitoAcordosPlanos           int64 = 18 // Acordos e planos prestacionais
	AmbitoOutrosValores           int64 = 19 // Outros valores
	AmbitoEntidadeBeneficiaria    int64 = 20 // Contribuições - Entidade Beneficiária
)

var ambitoLabels = map[int64]string{
	AmbitoEntidadeEmpregadora:     "Contribuições - Entidade Empregadora",
	AmbitoTrabalhadorIndependente: "Contribuições - Trabalhador Independente",
	AmbitoSeguroSocialVoluntario:  "Contribuições - Seguro Social Voluntário",
	AmbitoProdutorAgricolaAcores:  "Contribuições - Produtor Agrícola dos Açores",
	AmbitoServicoDomestico:        "Contribuições - Serviço Doméstico",
	AmbitoEntidadeContratante:     "Contribuições - Entidade Contratante",
	AmbitoContraordenacoes:        "Contraordenações",
	AmbitoAcordosPlanos:           "Acordos e planos prestacionais",
	AmbitoOutrosValores:           "Outros valores",
	AmbitoEntidadeBeneficiaria:    "Contribuições - Entidade Beneficiária",
}

// ValidAmbito reports whether a is a valid CI-O084 payment document scope (11..20).
func ValidAmbito(a int64) bool {
	_, ok := ambitoLabels[a]
	return ok
}

// AmbitoLabel returns the Portuguese label for a CI payment scope.
func AmbitoLabel(a int64) string {
	return ambitoLabels[a]
}

// Contract modalities from QLF-O1051 (comunicar-vinculo-trabalhador-enquadramento-input).
var validModalidadesContrato = map[string]bool{
	"A": true, "C": true, "AA": true, "AB": true, "S": true,
	"B": true, "D": true, "BA": true, "BB": true, "R": true,
	"E": true, "EA": true, "EB": true, "O": true,
	"F": true, "FA": true, "FB": true, "N": true,
	"G": true, "GA": true, "GB": true, "Q": true,
	"H": true, "HA": true, "HB": true, "P": true,
	"I": true,
}

// ValidModalidadeContrato reports whether m is an official QLF-O1051 contract modality code.
func ValidModalidadeContrato(m string) bool {
	return validModalidadesContrato[m]
}

// Work arrangement codes (QLF-O1051 prestacao-trabalho).
const (
	PrestacaoPresencial          = "P" // Presencial
	PrestacaoTeletrabalhoTotal   = "T" // Teletrabalho total
	PrestacaoTeletrabalhoParcial = "A" // Teletrabalho parcial
)

// ValidPrestacaoTrabalho reports whether p is P, T, or A.
func ValidPrestacaoTrabalho(p string) bool {
	return p == PrestacaoPresencial || p == PrestacaoTeletrabalhoTotal || p == PrestacaoTeletrabalhoParcial
}
