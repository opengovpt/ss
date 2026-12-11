package ss

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Env selects the Segurança Social PSi target environment.
type Env string

const (
	// EnvQuality targets the official Segurança Social PSi quality environment.
	EnvQuality Env = "quality"
	// EnvProd targets the official Segurança Social PSi production environment.
	EnvProd Env = "prod"
)

// Official Segurança Social PSi REST base URLs (Swagger basePath /ptss/rest).
const (
	BaseURLQuality = "https://extwww.seg-social.pt/ptss/rest"
	BaseURLProd    = "https://app.seg-social.pt/ptss/rest"
)

const maxResponseBytes = 8 << 20 // 8 MiB hard cap on PSi responses

// Config configures a Segurança Social PSi client.
// Provide either (NISS + Password) for HTTP Basic authentication or BearerToken
// for Bearer authentication.
type Config struct {
	Env         Env
	BaseURL     string // optional override; defaults from Env
	NISS        string // 11-digit NISS for Basic Auth
	Password    string // SSD password for Basic Auth
	BearerToken string // optional Bearer token (mutually exclusive with Password)
	HTTPClient  *http.Client
}

// Client calls Segurança Social Direta PSi REST endpoints.
type Client struct {
	baseURL     string
	niss        string
	password    string
	bearerToken string
	httpClient  *http.Client
}

// NewClient validates cfg and builds a PSi client.
func NewClient(cfg Config) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		switch cfg.Env {
		case "", EnvQuality:
			base = BaseURLQuality
		case EnvProd:
			base = BaseURLProd
		default:
			return nil, fmt.Errorf("unknown environment %q (use quality or prod)", cfg.Env)
		}
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid base URL %q", base)
	}
	if u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
		return nil, errors.New("refusing non-HTTPS base URL for non-loopback host")
	}

	hasBasic := cfg.NISS != "" || cfg.Password != ""
	hasBearer := strings.TrimSpace(cfg.BearerToken) != ""
	if hasBasic && hasBearer {
		return nil, errors.New("configure either NISS+Password or BearerToken, not both")
	}
	if !hasBasic && !hasBearer {
		return nil, errors.New("missing authentication: provide NISS and Password or BearerToken")
	}
	var cleanNISS string
	if hasBasic {
		if err := ValidateNISS(cfg.NISS); err != nil {
			return nil, fmt.Errorf("invalid NISS: %w", err)
		}
		if cfg.Password == "" {
			return nil, errors.New("password is required for Basic authentication")
		}
		cleanNISS = strings.TrimSpace(cfg.NISS)
	}

	var hc *http.Client
	if cfg.HTTPClient == nil {
		hc = &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	} else {
		cp := *cfg.HTTPClient
		if cp.CheckRedirect == nil {
			cp.CheckRedirect = func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			}
		}
		hc = &cp
	}

	return &Client{
		baseURL:     base,
		niss:        cleanNISS,
		password:    cfg.Password,
		bearerToken: strings.TrimSpace(cfg.BearerToken),
		httpClient:  hc,
	}, nil
}

func isLoopbackHost(host string) bool {
	host = strings.TrimRight(host, ".")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, reqBody any, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	} else {
		req.SetBasicAuth(c.niss, c.password)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("ss HTTP request failed: %w", scrubURLErr(err))
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxResponseBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return fmt.Errorf("%w: HTTP %d read response: %v", ErrUnknownOutcome, resp.StatusCode, err)
		}
		return fmt.Errorf("read response: %w", err)
	}
	if len(raw) > maxResponseBytes {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return fmt.Errorf("%w: HTTP %d response exceeded 8 MiB limit", ErrUnknownOutcome, resp.StatusCode)
		}
		return errors.New("ss API response exceeded 8 MiB limit")
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, raw)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: HTTP %d decode response: %v", ErrUnknownOutcome, resp.StatusCode, err)
	}
	return nil
}

func scrubURLErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s failed: %w", ue.Op, ue.Err)
	}
	return err
}

func parseAPIError(status int, raw []byte) *APIError {
	apiErr := &APIError{StatusCode: status}
	var parsed struct {
		Code            int    `json:"code"`
		CodigoResultado string `json:"codigoResultado"`
		Message         string `json:"message"`
		Mensagem        string `json:"mensagem"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &parsed) == nil {
		apiErr.Code = parsed.Code
		apiErr.CodigoResultado = sanitizeErrText(parsed.CodigoResultado)
		if parsed.Message != "" {
			apiErr.Message = sanitizeErrText(parsed.Message)
		} else if parsed.Mensagem != "" {
			apiErr.Message = sanitizeErrText(parsed.Mensagem)
		}
	}
	if apiErr.Message == "" {
		apiErr.Message = http.StatusText(status)
	}
	return apiErr
}

func sanitizeErrText(s string) string {
	var b strings.Builder
	b.Grow(min(len(s), 256))
	for _, r := range s {
		if b.Len() >= 256 {
			break
		}
		if r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// ---------- ASCD ----------

// SituacaoContributiva checks whether a taxpayer's contributory situation is regularized (ASCD-O113).
func (c *Client) SituacaoContributiva(ctx context.Context, nissSolicitante, nissSolicitado string) (*SituacaoContributivaResponse, error) {
	solicitante, err := ParseNISS(nissSolicitante)
	if err != nil {
		return nil, fmt.Errorf("nissSolicitante: %w", err)
	}
	solicitado, err := ParseNISS(nissSolicitado)
	if err != nil {
		return nil, fmt.Errorf("nissSolicitado: %w", err)
	}
	var out SituacaoContributivaResponse
	err = c.doJSON(ctx, http.MethodPost, "/ascd/declaracao/situacao-contributiva", nil, SituacaoContributivaRequest{
		NISSSolicitante: solicitante,
		NISSSolicitado:  solicitado,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------- EEAOC (Simplificação do Ciclo Contributivo) ----------

// Avisos lists active employer notices (EEAO-O083).
func (c *Client) Avisos(ctx context.Context, nissEE string) ([]Aviso, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	var out []Aviso
	err = c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/eeaoc/avisos/%d", ee), nil, nil, &out)
	return out, err
}

// ValoresApuradosAnual retrieves the annual contributory obligation summary (EEAO-O027).
func (c *Client) ValoresApuradosAnual(ctx context.Context, nissEE, ano string) (*ValoresApuradosAnual, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if err := ValidateYear(ano); err != nil {
		return nil, fmt.Errorf("ano: %w", err)
	}
	var out ValoresApuradosAnual
	err = c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/eeaoc/valores-apurados/entidade-empregadora/%d/anual/%s", ee, ano), nil, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ValoresApuradosMensal retrieves the monthly assessed values for an employer (EEAO-O028).
func (c *Client) ValoresApuradosMensal(ctx context.Context, nissEE, anoMes string) (*ValoresApuradosMensal, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if err := ValidateYearMonth(anoMes); err != nil {
		return nil, fmt.Errorf("anoMes: %w", err)
	}
	var out ValoresApuradosMensal
	err = c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/eeaoc/valores-apurados/entidade-empregadora/%d/mensal/ano-mes/%s", ee, anoMes), nil, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ValoresApuradosTrabalhador retrieves assessed monthly detail for a single worker (EEAO-O029).
func (c *Client) ValoresApuradosTrabalhador(ctx context.Context, nissEE, anoMes, nissTrabalhador string) (*ValoresApuradosTrabalhador, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if err := ValidateYearMonth(anoMes); err != nil {
		return nil, fmt.Errorf("anoMes: %w", err)
	}
	trab, err := ParseNISS(nissTrabalhador)
	if err != nil {
		return nil, fmt.Errorf("nissTrabalhador: %w", err)
	}
	var out ValoresApuradosTrabalhador
	path := fmt.Sprintf("/eeaoc/valores-apurados/entidade-empregadora/%d/ano-mes/%s/trabalhador/%d", ee, anoMes, trab)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ObrigacaoPorTrabalhador lists monthly obligation totals per worker (EEAO-O033).
// Page numbers are 0-based; size must be <= 50 (0 lets the server choose its default).
func (c *Client) ObrigacaoPorTrabalhador(ctx context.Context, nissEE, anoMes string, page, size int) ([]TrabalhadorObrigacaoMensal, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if err := ValidateYearMonth(anoMes); err != nil {
		return nil, fmt.Errorf("anoMes: %w", err)
	}
	if page < 0 {
		return nil, invalidInput("page must be >= 0")
	}
	if size < 0 || size > MaxPageSize {
		return nil, invalidInput(fmt.Sprintf("size must be between 0 and %d", MaxPageSize))
	}
	q := url.Values{}
	if page >= 0 && (page > 0 || size > 0) {
		q.Set("num-pagina", strconv.Itoa(page))
	}
	if size > 0 {
		q.Set("tam-pagina", strconv.Itoa(size))
	}
	var out []TrabalhadorObrigacaoMensal
	path := fmt.Sprintf("/eeaoc/entidade-empregadora/%d/ano-mes/%s/trabalhador", ee, anoMes)
	err = c.doJSON(ctx, http.MethodGet, path, q, nil, &out)
	return out, err
}

// ValoresApuradosTrabalhadores lists paginated detailed assessed values per worker (EEAO-O176).
// Page numbers are 0-based; size must be <= 50 (0 lets the server choose its default).
func (c *Client) ValoresApuradosTrabalhadores(ctx context.Context, nissEE, anoMes string, page, size int) (*ValoresApuradosTrabalhadoresPage, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if err := ValidateYearMonth(anoMes); err != nil {
		return nil, fmt.Errorf("anoMes: %w", err)
	}
	if page < 0 {
		return nil, invalidInput("page must be >= 0")
	}
	if size < 0 || size > MaxPageSize {
		return nil, invalidInput(fmt.Sprintf("size must be between 0 and %d", MaxPageSize))
	}
	q := url.Values{}
	if page >= 0 && (page > 0 || size > 0) {
		q.Set("num-pagina", strconv.Itoa(page))
	}
	if size > 0 {
		q.Set("tam-pagina", strconv.Itoa(size))
	}
	var out ValoresApuradosTrabalhadoresPage
	path := fmt.Sprintf("/eeaoc/entidade-empregadora/%d/ano-mes/%s/trabalhador/valores-apurados", ee, anoMes)
	if err := c.doJSON(ctx, http.MethodGet, path, q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ComprovativosEntrega lists remuneration delivery receipts (EEAO-O006).
func (c *Client) ComprovativosEntrega(ctx context.Context, nissEE string, filter ComprovativosFilter) ([]ComprovativoEntrega, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	q := url.Values{}
	if filter.PeriodoInicial != "" {
		if err := ValidateISODate(filter.PeriodoInicial); err != nil {
			return nil, fmt.Errorf("periodoInicial: %w", err)
		}
		q.Set("periodo-inicial", filter.PeriodoInicial)
	}
	if filter.PeriodoFinal != "" {
		if err := ValidateISODate(filter.PeriodoFinal); err != nil {
			return nil, fmt.Errorf("periodoFinal: %w", err)
		}
		q.Set("periodo-final", filter.PeriodoFinal)
	}
	if filter.IdentificacaoComunicacao != "" {
		q.Set("identificacao-comunicacao", filter.IdentificacaoComunicacao)
	}
	var out []ComprovativoEntrega
	path := fmt.Sprintf("/eeaoc/valores-comunicados/entidade-empregadora/%d/comprovativo", ee)
	err = c.doJSON(ctx, http.MethodGet, path, q, nil, &out)
	return out, err
}

// Alertas lists validation alerts on communicated remuneration values (EEAO-O162 v2).
func (c *Client) Alertas(ctx context.Context, nissEE string, filter AlertasFilter) ([]AlertaValorComunicado, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	q := url.Values{}
	if filter.Comprovativo != "" {
		q.Set("comprovativo", filter.Comprovativo)
	}
	if filter.NISSTrabalhador != "" {
		trab, err := ParseNISS(filter.NISSTrabalhador)
		if err != nil {
			return nil, fmt.Errorf("nissTrabalhador: %w", err)
		}
		q.Set("niss-trabalhador", strconv.FormatInt(trab, 10))
	}
	if filter.AnoMesInicio != "" {
		if err := ValidateYearMonth(filter.AnoMesInicio); err != nil {
			return nil, fmt.Errorf("anoMesInicio: %w", err)
		}
		q.Set("ano-mes-inicio", filter.AnoMesInicio)
	}
	if filter.AnoMesFim != "" {
		if err := ValidateYearMonth(filter.AnoMesFim); err != nil {
			return nil, fmt.Errorf("anoMesFim: %w", err)
		}
		q.Set("ano-mes-fim", filter.AnoMesFim)
	}
	var out []AlertaValorComunicado
	path := fmt.Sprintf("/eeaoc/valores-comunicados/entidade-empregadora/v2/%d/alertas", ee)
	err = c.doJSON(ctx, http.MethodGet, path, q, nil, &out)
	return out, err
}

// ComprovativoConfirmacao fetches confirmation proof for a monthly obligation (EEAO-O170).
func (c *Client) ComprovativoConfirmacao(ctx context.Context, nissEE, anoMes string) (*ComprovativoConfirmacao, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if err := ValidateYearMonth(anoMes); err != nil {
		return nil, fmt.Errorf("anoMes: %w", err)
	}
	q := url.Values{"ano-mes": {anoMes}}
	var out ComprovativoConfirmacao
	path := fmt.Sprintf("/eeaoc/obrigacao-contributiva/entidade-empregadora/%d/comprovativo-confirmacao", ee)
	if err := c.doJSON(ctx, http.MethodGet, path, q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MotivosPedido lists available late-submission request motives (EEAO-O062).
func (c *Client) MotivosPedido(ctx context.Context, nissEE string) ([]MotivoPedido, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	var out []MotivoPedido
	path := fmt.Sprintf("/eeaoc/pedido/entidade-empregadora/%d/motivos", ee)
	err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

// Pedidos lists late-submission requests for an employer (EEAO-O075).
// Per the OpenAPI specification, num-pagina is 0-based and tam-pagina is at most 50.
func (c *Client) Pedidos(ctx context.Context, nissEE string, page, size int) ([]PedidoResumo, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if page < 0 {
		return nil, invalidInput("page must be >= 0 (0-based)")
	}
	if size == 0 {
		size = 20
	}
	if size < 0 || size > MaxPageSize {
		return nil, invalidInput(fmt.Sprintf("size must be between 1 and %d", MaxPageSize))
	}
	q := url.Values{
		"num-pagina": {strconv.Itoa(page)},
		"tam-pagina": {strconv.Itoa(size)},
	}
	var out []PedidoResumo
	path := fmt.Sprintf("/eeaoc/pedido/entidade-empregadora/%d", ee)
	err = c.doJSON(ctx, http.MethodGet, path, q, nil, &out)
	return out, err
}

// EnviarRemuneracoes submits remuneration values under the SCC v2 model (EEAO-O158).
func (c *Client) EnviarRemuneracoes(ctx context.Context, nissEE string, valores []ValorRemuneracaoAcerto) (*EnviarRemuneracoesResponse, error) {
	if issues := CheckRemuneracoes(nissEE, valores); len(issues) > 0 {
		return nil, issues[0]
	}
	ee, _ := ParseNISS(nissEE)
	var out EnviarRemuneracoesResponse
	path := fmt.Sprintf("/eeaoc/valores-remuneracao/entidade-empregadora/v2/%d", ee)
	if err := c.doJSON(ctx, http.MethodPost, path, nil, EnviarRemuneracoesRequest{Valores: valores}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ConfirmarObrigacao confirms the employer's monthly contributory obligation (EEAO-O173).
func (c *Client) ConfirmarObrigacao(ctx context.Context, nissEE string) (*ConfirmacaoObrigacaoResponse, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	var out ConfirmacaoObrigacaoResponse
	path := fmt.Sprintf("/eeaoc/obrigacao-contributiva/entidade-empregadora/v2/%d/confirmar", ee)
	if err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CriarPedido creates a post-deadline remuneration request (EEAO-O063).
func (c *Client) CriarPedido(ctx context.Context, nissEE string, req CriarPedidoRequest) (*CriarPedidoResponse, error) {
	ee, err := ParseNISS(nissEE)
	if err != nil {
		return nil, fmt.Errorf("nissEE: %w", err)
	}
	if req.NISSEntrega != 0 {
		if _, err := FormatNISS(req.NISSEntrega); err != nil {
			return nil, fmt.Errorf("nissEntrega: %w", err)
		}
	}
	if strings.TrimSpace(req.CodigoMotivo) == "" {
		return nil, invalidInput("codigoMotivo is required")
	}
	if s := string(req.NumeroPedidoOrigem); s != "" && !isValidJSONNonNegInt(s) {
		return nil, invalidInput("numeroPedidoOrigem must be a valid JSON unsigned integer without leading zeros")
	}
	var out CriarPedidoResponse
	path := fmt.Sprintf("/eeaoc/pedido/entidade-empregadora/%d", ee)
	if err := c.doJSON(ctx, http.MethodPost, path, nil, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------- CI (Conta Corrente e Documentos de Pagamento) ----------

func checkCIResult(code, msg string, allowed ...string) error {
	if strings.TrimSpace(code) == "" {
		return fmt.Errorf("%w: Segurança Social CI returned HTTP 200 without codigoResultado", ErrUnknownOutcome)
	}
	for _, ok := range allowed {
		if code == ok {
			return nil
		}
	}
	if msg == "" {
		msg = "Segurança Social CI returned non-success codigoResultado"
	}
	return &APIError{
		StatusCode:      http.StatusOK,
		CodigoResultado: sanitizeErrText(code),
		Message:         sanitizeErrText(msg),
	}
}

// ValoresAPagamento returns current amounts due grouped by scope (CI-O148).
func (c *Client) ValoresAPagamento(ctx context.Context, nissRepresentado string) (*ValoresAPagamentoResponse, error) {
	body := struct {
		NISSRepresentado string `json:"nissRepresentado,omitempty"`
	}{}
	if strings.TrimSpace(nissRepresentado) != "" {
		if err := ValidateNISS(nissRepresentado); err != nil {
			return nil, fmt.Errorf("nissRepresentado: %w", err)
		}
		body.NISSRepresentado = strings.TrimSpace(nissRepresentado)
	}
	var out ValoresAPagamentoResponse
	if err := c.doJSON(ctx, http.MethodPost, "/ci/documento-pagamento/lista-valores-a-pagamento", nil, body, &out); err != nil {
		return nil, err
	}
	if err := checkCIResult(out.CodigoResultado, "", "1", "4", "15"); err != nil {
		return nil, err
	}
	return &out, nil
}

// DocumentosPagamento lists issued payment documents and Multibanco/IBAN references (CI-O082).
func (c *Client) DocumentosPagamento(ctx context.Context, nissRepresentado string) (*ConsultaDocumentosPagamentoResponse, error) {
	q := url.Values{}
	if strings.TrimSpace(nissRepresentado) != "" {
		if err := ValidateNISS(nissRepresentado); err != nil {
			return nil, fmt.Errorf("nissRepresentado: %w", err)
		}
		q.Set("niss-representado", strings.TrimSpace(nissRepresentado))
	}
	var out ConsultaDocumentosPagamentoResponse
	if err := c.doJSON(ctx, http.MethodGet, "/ci/documento-pagamento/consulta", q, nil, &out); err != nil {
		return nil, err
	}
	if err := checkCIResult(out.CodigoResultado, out.Mensagem, "1", "4"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ComprovativosPagamento lists payment receipts for a given year (CI-O080).
func (c *Client) ComprovativosPagamento(ctx context.Context, anoPagamento, nissRepresentado string) (*ConsultaComprovativosPagamentoResponse, error) {
	if err := ValidateYear(anoPagamento); err != nil {
		return nil, fmt.Errorf("anoPagamento: %w", err)
	}
	q := url.Values{}
	if strings.TrimSpace(nissRepresentado) != "" {
		if err := ValidateNISS(nissRepresentado); err != nil {
			return nil, fmt.Errorf("nissRepresentado: %w", err)
		}
		q.Set("niss-representado", strings.TrimSpace(nissRepresentado))
	}
	var out ConsultaComprovativosPagamentoResponse
	path := fmt.Sprintf("/ci/comprovativos-pagamento/%s", anoPagamento)
	if err := c.doJSON(ctx, http.MethodGet, path, q, nil, &out); err != nil {
		return nil, err
	}
	if err := checkCIResult(out.CodigoResultado, out.Mensagem, "1", "4"); err != nil {
		return nil, err
	}
	return &out, nil
}

// PedirEmissaoPagamento requests issuance of a payment document for a scope (CI-O084 POST).
func (c *Client) PedirEmissaoPagamento(ctx context.Context, req PedidoEmissaoPagamentoRequest) (*PedidoEmissaoPagamentoResponse, error) {
	if issues := CheckPedidoEmissao(req); len(issues) > 0 {
		return nil, issues[0]
	}
	req.NISSRepresentado = strings.TrimSpace(req.NISSRepresentado)
	var out PedidoEmissaoPagamentoResponse
	if err := c.doJSON(ctx, http.MethodPost, "/ci/documento-pagamento/pedido-emissao", nil, req, &out); err != nil {
		return nil, err
	}
	if err := checkCIResult(out.CodigoResultado, out.Mensagem, "1", "10", "11"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ConsultarPedidoEmissao checks the result of an asynchronous payment document issuance request (CI-O084 GET).
func (c *Client) ConsultarPedidoEmissao(ctx context.Context, chave string) (*ConsultaPedidoEmissaoResponse, error) {
	chave = strings.TrimSpace(chave)
	if err := ValidateDocumentID(chave); err != nil {
		return nil, fmt.Errorf("chave: %w", err)
	}
	var out ConsultaPedidoEmissaoResponse
	path := fmt.Sprintf("/ci/documento-pagamento/consulta-pedido/%s", url.PathEscape(chave))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		return nil, err
	}
	if err := checkCIResult(out.CodigoResultado, out.Mensagem, "1", "10", "15"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelarDocumentoPagamento cancels an unpaid payment document (CI-O081 PUT).
func (c *Client) CancelarDocumentoPagamento(ctx context.Context, identificadorDocumento, nissRepresentado string) (*CancelamentoDocumentoPagamentoResponse, error) {
	id := strings.TrimSpace(identificadorDocumento)
	if err := ValidateDocumentID(id); err != nil {
		return nil, fmt.Errorf("identificadorDocumento: %w", err)
	}
	q := url.Values{}
	if strings.TrimSpace(nissRepresentado) != "" {
		if err := ValidateNISS(nissRepresentado); err != nil {
			return nil, fmt.Errorf("nissRepresentado: %w", err)
		}
		q.Set("niss-representado", strings.TrimSpace(nissRepresentado))
	}
	var out CancelamentoDocumentoPagamentoResponse
	path := fmt.Sprintf("/ci/documento-pagamento/%s", url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodPut, path, q, nil, &out); err != nil {
		return nil, err
	}
	if err := checkCIResult(out.CodigoResultado, out.Mensagem, "1"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------- QLF (Vínculos e Remunerações Permanentes) ----------

// ConsultarRemuneracoesPermanentes queries permanent remunerations declared for workers (QLF-O1081).
func (c *Client) ConsultarRemuneracoesPermanentes(ctx context.Context, req ConsultarRemuneracoesPermanentesRequest) (*RemuneracoesPermanentesResponse, error) {
	if _, err := FormatNISS(req.NISSEntidadeEmpregadora); err != nil {
		return nil, fmt.Errorf("nissEntidadeEmpregadora: %w", err)
	}
	for i, w := range req.NISSTrabalhadores {
		if _, err := FormatNISS(w); err != nil {
			return nil, fmt.Errorf("nissTrabalhadores[%d]: %w", i, err)
		}
	}
	if req.DataInicio != "" {
		if err := ValidateISODate(req.DataInicio); err != nil {
			return nil, fmt.Errorf("dataInicio: %w", err)
		}
	}
	if req.DataFim != "" {
		if err := ValidateISODate(req.DataFim); err != nil {
			return nil, fmt.Errorf("dataFim: %w", err)
		}
	}
	if req.NumeroPagina < 0 {
		return nil, invalidInput("numeroPagina must be >= 0")
	}
	if req.NumeroRegistos < 0 {
		return nil, invalidInput("numeroRegistos must be >= 0")
	}
	var out RemuneracoesPermanentesResponse
	if err := c.doJSON(ctx, http.MethodPost, "/qlf/tco/remuneracoes/permanentes/trabalhadores", nil, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ComunicarVinculo registers a worker admission / employment link (QLF-O1051).
func (c *Client) ComunicarVinculo(ctx context.Context, req ComunicarVinculoRequest) error {
	if issues := CheckVinculo(req); len(issues) > 0 {
		return issues[0]
	}
	return c.doJSON(ctx, http.MethodPost, "/qlf/tco/vinculos/pedido", nil, req, nil)
}

// ComunicarRemuneracoesPermanentes updates permanent remunerations for a worker (QLF-O1083).
func (c *Client) ComunicarRemuneracoesPermanentes(ctx context.Context, req ComunicarRemuneracoesPermanentesRequest) error {
	if issues := CheckRemuneracoesPermanentes(req); len(issues) > 0 {
		return issues[0]
	}
	return c.doJSON(ctx, http.MethodPut, "/qlf/tco/remuneracoes/permanentes/trabalhador", nil, req, nil)
}
