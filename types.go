package ss

import (
	"encoding/json"
	"errors"
	"fmt"
)

var (
	// ErrInvalidInput indicates a caller-supplied argument failed local validation
	// before any network request was sent to Segurança Social.
	ErrInvalidInput = errors.New("ss: invalid input")
	// ErrUnknownOutcome indicates a request was sent to Segurança Social and may have
	// been accepted (e.g. HTTP 2xx with an undecodable response body), so callers
	// must verify status in Segurança Social Direta before retrying.
	ErrUnknownOutcome = errors.New("ss: outcome unknown after transmission")
)

// Issue describes a local pre-submission validation finding.
type Issue struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func (i Issue) Error() string {
	if i.Field != "" {
		return fmt.Sprintf("%s (%s): %s", i.Code, i.Field, i.Message)
	}
	return fmt.Sprintf("%s: %s", i.Code, i.Message)
}

// APIError is returned when a Segurança Social PSi endpoint responds with a
// non-2xx HTTP status code. It never includes credentials or raw tokens.
type APIError struct {
	StatusCode      int    `json:"statusCode"`
	Code            int    `json:"code,omitempty"`
	CodigoResultado string `json:"codigoResultado,omitempty"`
	Message         string `json:"message"`
}

func (e *APIError) Error() string {
	if e.CodigoResultado != "" {
		return fmt.Sprintf("ss API HTTP %d (codigoResultado=%s): %s", e.StatusCode, e.CodigoResultado, e.Message)
	}
	if e.Code != 0 {
		return fmt.Sprintf("ss API HTTP %d (code=%d): %s", e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("ss API HTTP %d: %s", e.StatusCode, e.Message)
}

// ---------- ASCD: Declaração de Situação Contributiva (ASCD-O113) ----------

// SituacaoContributivaRequest is the input for POST /ascd/declaracao/situacao-contributiva.
type SituacaoContributivaRequest struct {
	NISSSolicitante int64 `json:"nissSolicitante"`
	NISSSolicitado  int64 `json:"nissSolicitado"`
}

// SituacaoContributivaResponse is returned by ASCD-O113.
type SituacaoContributivaResponse struct {
	Caminho      string `json:"caminho"`
	Regularizada bool   `json:"situacaoContributivaRegularizada"`
}

// ---------- EEAOC: Simplificação do Ciclo Contributivo (DL 127/2025) ----------

// Aviso is an employer notice returned by EEAO-O083 (GET /eeaoc/avisos/{niss-ee}).
type Aviso struct {
	Resumo    string `json:"resumoAviso"`
	Descricao string `json:"descricaoAviso"`
}

// HistoricoMensal is one monthly row inside ConsultarValoresApuradosAnualDTO (EEAO-O027).
type HistoricoMensal struct {
	AnoMes             string  `json:"anoMes"`
	TotalTrabalhadores int     `json:"totalTrabalhadores"`
	Remuneracao        float64 `json:"remuneracao"`
	Obrigacao          float64 `json:"obrigacao"`
	Estado             string  `json:"estado"` // PREVISTO | APURADO
}

// ValoresApuradosAnual is returned by EEAO-O027.
type ValoresApuradosAnual struct {
	DataAdesao              string            `json:"dataAdesao"`
	ObrigacoesContributivas []HistoricoMensal `json:"obrigacoesContributivas"`
}

// RemuneracaoMensal aggregates monthly remuneration by nature code.
type RemuneracaoMensal struct {
	Natureza    string  `json:"natureza"`
	Remuneracao float64 `json:"remuneracao"`
}

// ContribuicaoMensal aggregates monthly contributions by regime (enquadramento).
type ContribuicaoMensal struct {
	Enquadramento string  `json:"enquadramento"`
	Contribuicao  float64 `json:"contribuicao"`
}

// ReducaoMensal aggregates monthly reductions by measure.
type ReducaoMensal struct {
	Medida  string  `json:"medida"`
	Reducao float64 `json:"reducao"`
}

// ValoresApuradosMensal is returned by EEAO-O028.
type ValoresApuradosMensal struct {
	AnoMes             string               `json:"anoMes"`
	TotalTrabalhadores int                  `json:"totalTrabalhadores"`
	TotalRemuneracao   float64              `json:"totalRemuneracao"`
	TotalContribuicao  float64              `json:"totalContribuicao"`
	TotalReducao       float64              `json:"totalReducao"`
	TotalObrigacao     float64              `json:"totalObrigacao"`
	Remuneracoes       []RemuneracaoMensal  `json:"remuneracoes"`
	Contribuicoes      []ContribuicaoMensal `json:"contribuicoes"`
	Reducoes           []ReducaoMensal      `json:"reducoes"`
}

// InatividadeTrabalhador describes a period of inactivity inside worker detail.
type InatividadeTrabalhador struct {
	DataInicio string `json:"dataInicio"`
	DataFim    string `json:"dataFim"`
	Motivo     string `json:"motivo"`
}

// DetalheRemuneracaoTrabalhador is one remuneration slice for a worker (EEAO-O029 / O176).
type DetalheRemuneracaoTrabalhador struct {
	DataInicio      string                   `json:"dataInicio"`
	DataFim         string                   `json:"dataFim"`
	Natureza        string                   `json:"natureza"`
	Remuneracao     float64                  `json:"remuneracao"`
	DiasTrabalho    float64                  `json:"diasTrabalho"`
	Origem          string                   `json:"origem"` // Seguranca_Social | Entidade_Empregadora
	DiasInatividade float64                  `json:"diasInatividade"`
	Inatividades    []InatividadeTrabalhador `json:"inatividades,omitempty"`
}

// DetalheContribuicaoTrabalhador is one contribution calculation slice for a worker.
type DetalheContribuicaoTrabalhador struct {
	DataInicio                    string  `json:"dataInicio"`
	DataFim                       string  `json:"dataFim"`
	Enquadramento                 string  `json:"enquadramento"`
	ValorCotizacao                float64 `json:"valorCotizacao"`
	TaxaCotizacao                 float64 `json:"taxaCotizacao"`
	ValorComplementarCotizacao    float64 `json:"valorComplementarCotizacao"`
	TaxaComplementarCotizacao     float64 `json:"taxaComplementarCotizacao"`
	ValorContribuicao             float64 `json:"valorContribuicao"`
	TaxaContribuicao              float64 `json:"taxaContribuicao"`
	ValorComplementarContribuicao float64 `json:"valorComplementarContribuicao"`
	TaxaComplementarContribuicao  float64 `json:"taxaComplementarContribuicao"`
	Obrigacao                     float64 `json:"obrigacao"`
}

// ValorDataLimitePagamento gives an amount and payment due date.
type ValorDataLimitePagamento struct {
	Valor               float64 `json:"valor"`
	DataLimitePagamento string  `json:"dataLimitePagamento"`
}

// DetalheContribuicaoNatureza gives contribution breakdown by nature.
type DetalheContribuicaoNatureza struct {
	Natureza                   string                     `json:"natureza"`
	Enquadramento              string                     `json:"enquadramento"`
	Motivo                     string                     `json:"motivo"`
	Tipo                       string                     `json:"tipo"`
	Valor                      float64                    `json:"valor"`
	ValoresDataLimitePagamento []ValorDataLimitePagamento `json:"valoresDataLimitePagamento,omitempty"`
}

// ValoresApuradosTrabalhador is returned by EEAO-O029.
type ValoresApuradosTrabalhador struct {
	AnoMes               string                           `json:"anoMes"`
	NISSTrabalhador      int64                            `json:"nissTrabalhador"`
	TotalRemuneracao     float64                          `json:"totalRemuneracao"`
	TotalContribuicao    float64                          `json:"totalContribuicao"`
	TotalReducao         float64                          `json:"totalReducao"`
	TotalObrigacao       float64                          `json:"totalObrigacao"`
	Remuneracoes         []DetalheRemuneracaoTrabalhador  `json:"remuneracoes"`
	Contribuicoes        []DetalheContribuicaoTrabalhador `json:"contribuicoes"`
	DetalhesContribuicao []DetalheContribuicaoNatureza    `json:"detalhesContribuicao"`
}

// TrabalhadorObrigacaoMensal is returned in a slice by EEAO-O033.
type TrabalhadorObrigacaoMensal struct {
	NISSTrabalhador int64   `json:"nissTrabalhador"`
	DiasTrabalho    float64 `json:"diasTrabalho"`
	Remuneracao     float64 `json:"remuneracao"`
	Obrigacao       float64 `json:"obrigacao"`
}

// MetadadosPaginacao represents pagination metadata returned by EEAO-O176.
type MetadadosPaginacao struct {
	Pagina        int    `json:"pagina"`
	TotalPaginas  int    `json:"totalPaginas"`
	ProximaPagina string `json:"proximaPagina,omitempty"`
	TamPagina     int    `json:"tamPagina"`
	Total         int64  `json:"total"`
}

// ValoresApuradosTrabalhadorResumo is one entry in ValoresApuradosTrabalhadoresPage (EEAO-O176).
type ValoresApuradosTrabalhadorResumo struct {
	NISSTrabalhador      int64                            `json:"nissTrabalhador"`
	DiasTrabalho         float64                          `json:"diasTrabalho"`
	TotalRemuneracao     float64                          `json:"totalRemuneracao"`
	TotalContribuicao    float64                          `json:"totalContribuicao"`
	TotalReducao         float64                          `json:"totalReducao"`
	TotalObrigacao       float64                          `json:"totalObrigacao"`
	Remuneracoes         []DetalheRemuneracaoTrabalhador  `json:"remuneracoes,omitempty"`
	Contribuicoes        []DetalheContribuicaoTrabalhador `json:"contribuicoes,omitempty"`
	DetalhesContribuicao []DetalheContribuicaoNatureza    `json:"detalhesContribuicao,omitempty"`
}

// ValoresApuradosTrabalhadoresPage is returned by EEAO-O176.
type ValoresApuradosTrabalhadoresPage struct {
	DataVersao         string                             `json:"dataVersao"`
	ListaTrabalhadores []ValoresApuradosTrabalhadorResumo `json:"listaTrabalhadores"`
	Metadados          *MetadadosPaginacao                `json:"metadados,omitempty"`
}

// ValorRemuneracaoAcerto is one remuneration line sent to EEAO-O158
// (POST /eeaoc/valores-remuneracao/entidade-empregadora/v2/{niss-ee}).
type ValorRemuneracaoAcerto struct {
	NISSTrabalhador     int64       `json:"nissTrabalhador"`
	AnoMes              string      `json:"anoMes"`
	TipoQualificacao    string      `json:"tipoQualificacao"`
	NaturezaRemuneracao string      `json:"naturezaRemuneracao"`
	Dias                float64     `json:"dias"`
	Valor               float64     `json:"valor"`
	NumeroPedido        json.Number `json:"numeroPedido,omitempty"`
	Acerto              string      `json:"acerto"` // "SIM" or "NAO"
}

// EnviarRemuneracoesRequest wraps remuneration lines for EEAO-O158.
type EnviarRemuneracoesRequest struct {
	Valores []ValorRemuneracaoAcerto `json:"valores"`
}

// EnviarRemuneracoesResponse is returned by EEAO-O158 (HTTP 201).
type EnviarRemuneracoesResponse struct {
	ComprovativoEntrega string `json:"comprovativoEntrega"`
}

// ComprovativosFilter holds optional query filters for EEAO-O006.
type ComprovativosFilter struct {
	PeriodoInicial           string // YYYY-MM-DD
	PeriodoFinal             string // YYYY-MM-DD
	IdentificacaoComunicacao string
}

// ComprovativoEntrega is returned in a slice by EEAO-O006.
type ComprovativoEntrega struct {
	IdentificacaoComunicacao    string  `json:"identificacaoComunicacao"`
	IdentificacaoComunicacaoPDF string  `json:"identificacaoComunicacaoPDF"`
	NISSEE                      int64   `json:"nissEE"`
	NISSEntrega                 int64   `json:"nissEntrega"`
	DataComunicacao             string  `json:"dataComunicacao"`
	NumeroRegistos              int64   `json:"numeroRegistos"`
	TotalValor                  float64 `json:"totalValor"`
}

// AlertasFilter holds optional query filters for EEAO-O162.
type AlertasFilter struct {
	Comprovativo    string
	NISSTrabalhador string
	AnoMesInicio    string // YYYYMM
	AnoMesFim       string // YYYYMM
}

// AlertaValorComunicadoDetalhe describes the remuneration line triggering an alert.
type AlertaValorComunicadoDetalhe struct {
	NISSEE                       int64   `json:"nissEE"`
	NISSEntrega                  int64   `json:"nissEntrega"`
	DataComunicacao              string  `json:"dataComunicacao"`
	ComprovativoEntrega          string  `json:"comprovativoEntrega"`
	NISSTrabalhador              int64   `json:"nissTrabalhador"`
	AnoMes                       string  `json:"anoMes"`
	TipoQualificacao             string  `json:"tipoQualificacao"`
	NaturezaRemuneracao          string  `json:"naturezaRemuneracao"`
	Dias                         float64 `json:"dias"`
	Valor                        float64 `json:"valor"`
	Acerto                       string  `json:"acerto"`
	DiasDiferenca                float64 `json:"diasDiferenca"`
	ValorDiferenca               float64 `json:"valorDiferenca"`
	ComprovativoEntregaDiferenca string  `json:"comprovativoEntregaDiferenca"`
}

// AlertaValorComunicado is returned in a slice by EEAO-O162.
type AlertaValorComunicado struct {
	ResumoAlerta    string                       `json:"resumoAlerta"`
	DescricaoAlerta string                       `json:"descricaoAlerta"`
	ValorComunicado AlertaValorComunicadoDetalhe `json:"valorComunicado"`
}

// ConfirmacaoObrigacaoResponse is returned by EEAO-O173.
type ConfirmacaoObrigacaoResponse struct {
	Codigo   string `json:"codigo"`
	Mensagem string `json:"mensagem"`
}

// UnmarshalJSON accepts both "mensagem" (schema) and "message" (Swagger example).
func (c *ConfirmacaoObrigacaoResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		Codigo   string `json:"codigo"`
		Mensagem string `json:"mensagem"`
		Message  string `json:"message"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.Codigo = raw.Codigo
	if raw.Mensagem != "" {
		c.Mensagem = raw.Mensagem
	} else {
		c.Mensagem = raw.Message
	}
	return nil
}

// ComprovativoConfirmacao is returned by EEAO-O170.
type ComprovativoConfirmacao struct {
	Mensagem              string `json:"mensagem"`
	IdentificadorFicheiro string `json:"identificadorFicheiro"`
}

// UnmarshalJSON accepts both "mensagem" (schema) and "message" (Swagger example).
func (c *ComprovativoConfirmacao) UnmarshalJSON(data []byte) error {
	var raw struct {
		Mensagem              string `json:"mensagem"`
		Message               string `json:"message"`
		IdentificadorFicheiro string `json:"identificadorFicheiro"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.IdentificadorFicheiro = raw.IdentificadorFicheiro
	if raw.Mensagem != "" {
		c.Mensagem = raw.Mensagem
	} else {
		c.Mensagem = raw.Message
	}
	return nil
}

// MotivoPedidoCampo describes a required/optional field on a late-submission request motive.
type MotivoPedidoCampo struct {
	CodigoCampo string `json:"codigoCampo"`
	NomeCampo   string `json:"nomeCampo"`
	Obrigatorio string `json:"obrigatorio"`
	TipoCampo   string `json:"tipoCampo"`
}

// MotivoTrabalhadorNatureza describes a worker/period/nature entry on a request motive.
type MotivoTrabalhadorNatureza struct {
	NISSTrabalhador int64  `json:"nissTrabalhador"`
	AnoMes          string `json:"anoMes"`
	Natureza        string `json:"natureza"`
}

// MotivoPedido is returned in a slice by EEAO-O062.
type MotivoPedido struct {
	CodigoMotivo                        string                      `json:"codigoMotivo"`
	NomeMotivo                          string                      `json:"nomeMotivo"`
	DescricaoGeralMotivo                string                      `json:"descricaoGeralMotivo"`
	DescricaoFicheirosMotivo            string                      `json:"descricaoFicheirosMotivo,omitempty"`
	NumDocumentosAnexar                 int                         `json:"numDocumentosAnexar"`
	Campos                              []MotivoPedidoCampo         `json:"campos"`
	ListaTrabalhadoresAnoMesesNaturezas []MotivoTrabalhadorNatureza `json:"listaTrabalhadoresAnoMesesNaturezas,omitempty"`
}

// PedidoResumo is returned in a slice by EEAO-O075.
type PedidoResumo struct {
	DataSubmissao string `json:"dataSubmissao"`
	Motivo        string `json:"motivo"`
	Numero        string `json:"numero"`
	Estado        string `json:"estado"`
}

// UnmarshalJSON accepts "numero" as either a JSON string or JSON number (as in the OpenAPI example).
func (p *PedidoResumo) UnmarshalJSON(data []byte) error {
	var raw struct {
		DataSubmissao string          `json:"dataSubmissao"`
		Motivo        string          `json:"motivo"`
		Numero        json.RawMessage `json:"numero"`
		Estado        string          `json:"estado"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.DataSubmissao = raw.DataSubmissao
	p.Motivo = raw.Motivo
	p.Estado = raw.Estado
	if len(raw.Numero) > 0 && string(raw.Numero) != "null" {
		var s string
		if err := json.Unmarshal(raw.Numero, &s); err == nil {
			p.Numero = s
		} else {
			var n json.Number
			if err := json.Unmarshal(raw.Numero, &n); err != nil {
				return fmt.Errorf("numero: %w", err)
			}
			p.Numero = n.String()
		}
	}
	return nil
}

// CriarPedidoRequest is sent to EEAO-O063.
type CriarPedidoRequest struct {
	NISSEntrega        int64       `json:"nissEntrega,omitempty"`
	CodigoMotivo       string      `json:"codigoMotivo"`
	NumeroPedidoOrigem json.Number `json:"numeroPedidoOrigem,omitempty"`
}

// CriarPedidoResponse is returned by EEAO-O063 (HTTP 201).
type CriarPedidoResponse struct {
	NumeroPedido  string `json:"numeroPedido"`
	DataExpiracao string `json:"dataExpiracao"`
}

// UnmarshalJSON accepts "numeroPedido" as either a JSON string or JSON number.
func (r *CriarPedidoResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		NumeroPedido  json.RawMessage `json:"numeroPedido"`
		DataExpiracao string          `json:"dataExpiracao"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.DataExpiracao = raw.DataExpiracao
	if len(raw.NumeroPedido) > 0 && string(raw.NumeroPedido) != "null" {
		var s string
		if err := json.Unmarshal(raw.NumeroPedido, &s); err == nil {
			r.NumeroPedido = s
		} else {
			var n json.Number
			if err := json.Unmarshal(raw.NumeroPedido, &n); err != nil {
				return fmt.Errorf("numeroPedido: %w", err)
			}
			r.NumeroPedido = n.String()
		}
	}
	return nil
}

// ---------- CI: Conta Corrente e Documentos de Pagamento ----------

// DebitoAgrupado is one debt line inside NaturezaDebito (CI-O148).
type DebitoAgrupado struct {
	ID        string  `json:"id"`
	Descricao string  `json:"descricao"`
	Valor     float64 `json:"valor"`
	Coimas    float64 `json:"coimas"`
	Custas    float64 `json:"custas"`
	Juros     float64 `json:"juros"`
	Total     float64 `json:"total"`
}

// NaturezaDebito groups amounts due by scope (CI-O148).
type NaturezaDebito struct {
	Nome                 string           `json:"nome"`
	ValorTotal           float64          `json:"valorTotal"`
	DebitosAgrupadosList []DebitoAgrupado `json:"debitosAgrupadosList"`
}

// ValoresAPagamentoResponse is returned by CI-O148.
type ValoresAPagamentoResponse struct {
	CodigoResultado string           `json:"codigoResultado"`
	ValorTotal      float64          `json:"valorTotal"`
	Ambitos         []NaturezaDebito `json:"ambitos"`
}

// PagamentoTransferencia holds bank transfer payment coordinates.
type PagamentoTransferencia struct {
	IBAN                        string `json:"iban,omitempty"`
	SWIFT                       string `json:"swift,omitempty"`
	ReferenciaPagamentoInvalida string `json:"referenciaPagamentoInvalida,omitempty"`
}

// PagamentoMultibanco holds Multibanco entity/reference coordinates.
type PagamentoMultibanco struct {
	EntidadeMultibanco          int32  `json:"entidadeMultibanco,omitempty"`
	ReferenciaMultibanco        string `json:"referenciaMultibanco,omitempty"`
	ReferenciaPagamentoInvalida string `json:"referenciaPagamentoInvalida,omitempty"`
}

// PagamentoDebitoDireto holds direct debit details.
type PagamentoDebitoDireto struct {
	NumeroAutorizacao int64  `json:"numeroAutorizacao,omitempty"`
	DataCobranca      string `json:"dataCobranca,omitempty"`
}

// ReferenciaPagamento lists payment channels available for a payment document.
type ReferenciaPagamento struct {
	Tesouraria            string                  `json:"pagamentoTesouraria"`
	TransferenciaBancaria *PagamentoTransferencia `json:"pagamentoTransferenciaBancaria,omitempty"`
	Multibanco            *PagamentoMultibanco    `json:"pagamentoMultibanco,omitempty"`
	DebitoDireto          *PagamentoDebitoDireto  `json:"pagamentoDebitoDireto,omitempty"`
}

// DocumentoPagamento represents an active payment document (CI-O082 / CI-O084).
type DocumentoPagamento struct {
	NISS                     int64               `json:"niss"`
	Tipo                     string              `json:"tipo"`
	Subtipo                  string              `json:"subtipo"`
	Descritivo               string              `json:"descritivo"`
	NumeroDocumentoPagamento int64               `json:"numeroDocumentoPagamento"`
	DataValidade             string              `json:"dataValidade"`
	Valor                    float64             `json:"valor"`
	Referencia               ReferenciaPagamento `json:"referenciaDocumentoPagamento"`
}

// ConsultaDocumentosPagamentoResponse is returned by CI-O082.
type ConsultaDocumentosPagamentoResponse struct {
	CodigoResultado string               `json:"codigoResultado"`
	Mensagem        string               `json:"mensagem,omitempty"`
	Resultado       []DocumentoPagamento `json:"resultado,omitempty"`
}

// ComprovativoPagamento represents a payment receipt (CI-O080).
type ComprovativoPagamento struct {
	NISS                      int64   `json:"niss"`
	DataPagamento             string  `json:"dataPagamento"`
	NumeroDocumentoPagamento  int64   `json:"numeroDocumentoPagamento"`
	MensagemNaturezaPagamento string  `json:"mensagemNaturezaPagamento"`
	ValorPago                 float64 `json:"valorPago"`
}

// ConsultaComprovativosPagamentoResponse is returned by CI-O080.
type ConsultaComprovativosPagamentoResponse struct {
	CodigoResultado string                  `json:"codigoResultado"`
	Mensagem        string                  `json:"mensagem,omitempty"`
	Resultado       []ComprovativoPagamento `json:"resultado,omitempty"`
}

// PedidoEmissaoPagamentoRequest is sent to CI-O084 (POST /ci/documento-pagamento/pedido-emissao).
type PedidoEmissaoPagamentoRequest struct {
	Ambito           int64  `json:"ambito"`
	NISSRepresentado string `json:"nissRepresentado,omitempty"`
}

// PedidoEmissaoPagamentoResponse is returned by CI-O084 POST.
type PedidoEmissaoPagamentoResponse struct {
	CodigoResultado string `json:"codigoResultado"`
	Mensagem        string `json:"mensagem,omitempty"`
	Chave           int64  `json:"chave,omitempty"`
}

// ConsultaPedidoEmissaoResponse is returned by CI-O084 GET.
type ConsultaPedidoEmissaoResponse struct {
	CodigoResultado string               `json:"codigoResultado"`
	Mensagem        string               `json:"mensagem,omitempty"`
	Resultado       []DocumentoPagamento `json:"resultado,omitempty"`
}

// CancelamentoDocumentoPagamentoResponse is returned by CI-O081 PUT.
type CancelamentoDocumentoPagamentoResponse struct {
	CodigoResultado string `json:"codigoResultado"`
	Mensagem        string `json:"mensagem,omitempty"`
}

// ---------- QLF: Vínculos e Remunerações Permanentes ----------

// ComunicarVinculoRequest is sent to QLF-O1051 (POST /qlf/tco/vinculos/pedido).
type ComunicarVinculoRequest struct {
	NISSEntidadeEmpregadora   int64    `json:"niss-entidade-empregadora"`
	NISSTrabalhador           int64    `json:"niss-trabalhador"`
	DataNascimento            string   `json:"data-nascimento"`
	ModalidadeContrato        string   `json:"modalidade-contrato"`
	PrestacaoTrabalho         string   `json:"prestacao-trabalho"`
	InicioContrato            string   `json:"inicio-contrato"`
	FimContrato               string   `json:"fim-contrato,omitempty"`
	Profissao                 string   `json:"profissao"`
	RemuneracaoBase           float64  `json:"remuneracao-base"`
	Diuturnidades             *float64 `json:"diuturnidades,omitempty"`
	PercentagemTrabalho       *float64 `json:"percentagem-trabalho,omitempty"`
	HorasTrabalho             *float64 `json:"horas-trabalho,omitempty"`
	DiasTrabalho              *float64 `json:"dias-trabalho,omitempty"`
	MotivoContrato            string   `json:"motivo-contrato,omitempty"`
	NISSTrabalhadorSubstituir int64    `json:"niss-trabalhador-substituir,omitempty"`
	LocalTrabalho             int32    `json:"local-trabalho"`
	Enquadramento             string   `json:"enquadramento"`
}

// ConsultarRemuneracoesPermanentesRequest is sent to QLF-O1081.
type ConsultarRemuneracoesPermanentesRequest struct {
	NISSEntidadeEmpregadora int64   `json:"nissEntidadeEmpregadora"`
	NISSTrabalhadores       []int64 `json:"nissTrabalhadores,omitempty"`
	DataInicio              string  `json:"dataInicio,omitempty"`
	DataFim                 string  `json:"dataFim,omitempty"`
	NumeroPagina            int32   `json:"numeroPagina,omitempty"`
	NumeroRegistos          int32   `json:"numeroRegistos,omitempty"`
}

// RemuneracaoPermanente is one row returned by QLF-O1081.
type RemuneracaoPermanente struct {
	NISSTrabalhador          int64   `json:"nissTrabalhador"`
	NomeTrabalhador          string  `json:"nomeTrabalhador"`
	DataComunicacao          string  `json:"dataComunicacao"`
	TipoRemuneracao          string  `json:"tipoRemuneracao"`
	DescricaoTipoRemuneracao string  `json:"descricaoTipoRemuneracao"`
	DataInicio               string  `json:"dataInicio"`
	DataFim                  string  `json:"dataFim,omitempty"`
	ValorRemuneracao         float64 `json:"valorRemuneracao"`
}

// RemuneracoesPermanentesResponse is returned by QLF-O1081.
type RemuneracoesPermanentesResponse struct {
	ExisteMaisResultados bool                    `json:"existeMaisResultados"`
	Remuneracoes         []RemuneracaoPermanente `json:"remuneracoes"`
}

// RemuneracaoPermanentePeriodo is one period slice in QLF-O1083.
type RemuneracaoPermanentePeriodo struct {
	DataInicioRemuneracao string  `json:"data-inicio-remuneracao"`
	DataFimRemuneracao    string  `json:"data-fim-remuneracao,omitempty"`
	ValorRemuneracao      float64 `json:"valor-remuneracao"`
}

// ComunicarRemuneracoesPermanentesRequest is sent to QLF-O1083.
type ComunicarRemuneracoesPermanentesRequest struct {
	NISSEntidadeEmpregadora int64                          `json:"niss-entidade-empregadora"`
	NISSTrabalhador         int64                          `json:"niss-trabalhador"`
	DataInicioPeriodo       string                         `json:"data-inicio-periodo"`
	DataFimPeriodo          string                         `json:"data-fim-periodo,omitempty"`
	TipoRemuneracao         string                         `json:"tipo-remuneracao"`
	Remuneracoes            []RemuneracaoPermanentePeriodo `json:"remuneracoes,omitempty"`
}
