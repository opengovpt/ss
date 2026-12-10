// Package fake implements a local in-memory Segurança Social Direta PSi
// simulator for development, testing, and live demos of ssd without touching
// extwww.seg-social.pt or app.seg-social.pt.
package fake

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opengovpt/ss"
)

// Server simulates Segurança Social PSi endpoints (ASCD, EEAOC, CI, QLF).
type Server struct {
	wantNISS string
	wantPass string

	mu           sync.Mutex
	seq          int64
	remuneracoes []ss.ComprovativoEntrega
	docs         map[int64]ss.DocumentoPagamento
	pedidos      map[int64][]ss.DocumentoPagamento
	vinculos     []ss.ComunicarVinculoRequest
	confirmed    bool
}

// New creates a new local PSi simulator. If wantNISS is empty, any valid 11-digit
// NISS and non-empty password are accepted.
func New(wantNISS, wantPass string) *Server {
	s := &Server{
		wantNISS: strings.TrimSpace(wantNISS),
		wantPass: wantPass,
		seq:      60569110,
		docs:     map[int64]ss.DocumentoPagamento{},
		pedidos:  map[int64][]ss.DocumentoPagamento{},
	}
	s.docs[60569111] = ss.DocumentoPagamento{
		NISS:                     20000073112,
		Tipo:                     "Contribuições",
		Subtipo:                  "Contribuições - Entidade Empregadora",
		Descritivo:               "Contribuições 202601 (simulador local)",
		NumeroDocumentoPagamento: 60569111,
		DataValidade:             "2026-02-20",
		Valor:                    1042.50,
		Referencia: ss.ReferenciaPagamento{
			Tesouraria: "S",
			Multibanco: &ss.PagamentoMultibanco{
				EntidadeMultibanco:   21056,
				ReferenciaMultibanco: "999999999",
			},
			TransferenciaBancaria: &ss.PagamentoTransferencia{
				IBAN:  "PT5001930566510900178546",
				SWIFT: "CTTVPTPL",
			},
		},
	}
	return s
}

// Handler returns the http.Handler serving /ptss/rest/* and root-prefixed PSi paths.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	h := s.withAuth(http.HandlerFunc(s.route))
	mux.Handle("/ptss/rest/", http.StripPrefix("/ptss/rest", h))
	mux.Handle("/", h)
	return mux
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") && strings.TrimSpace(auth[len("Bearer "):]) != "" {
			next.ServeHTTP(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user == "" || pass == "" || ss.ValidateNISS(user) != nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="ss-psi-fake"`)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "message": "autenticação inválida"})
			return
		}
		if s.wantNISS != "" {
			uOK := subtle.ConstantTimeCompare([]byte(user), []byte(s.wantNISS)) == 1
			pOK := subtle.ConstantTimeCompare([]byte(pass), []byte(s.wantPass)) == 1
			if !uOK || !pOK {
				w.Header().Set("WWW-Authenticate", `Basic realm="ss-psi-fake"`)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "message": "credenciais recusadas"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case r.Method == http.MethodPost && p == "/ascd/declaracao/situacao-contributiva":
		s.handleASCD(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/avisos/"):
		s.handleAvisos(w, r)
	case r.Method == http.MethodGet && strings.Contains(p, "/eeaoc/valores-apurados/entidade-empregadora/") && strings.Contains(p, "/anual/"):
		s.handleAnual(w, r)
	case r.Method == http.MethodGet && strings.Contains(p, "/eeaoc/valores-apurados/entidade-empregadora/") && strings.Contains(p, "/mensal/ano-mes/"):
		s.handleMensal(w, r)
	case r.Method == http.MethodGet && strings.Contains(p, "/eeaoc/valores-apurados/entidade-empregadora/") && strings.Contains(p, "/trabalhador/"):
		s.handleTrabalhador(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/entidade-empregadora/") && strings.HasSuffix(p, "/trabalhador/valores-apurados"):
		s.handleTrabalhadoresPage(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/entidade-empregadora/") && strings.HasSuffix(p, "/trabalhador"):
		s.handleTrabalhadoresResumo(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/valores-comunicados/entidade-empregadora/") && strings.HasSuffix(p, "/comprovativo"):
		s.handleComprovativosEntrega(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/valores-comunicados/entidade-empregadora/v2/") && strings.HasSuffix(p, "/alertas"):
		writeJSON(w, http.StatusOK, []ss.AlertaValorComunicado{})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/obrigacao-contributiva/entidade-empregadora/") && strings.HasSuffix(p, "/comprovativo-confirmacao"):
		writeJSON(w, http.StatusOK, ss.ComprovativoConfirmacao{
			Mensagem:              "Comprovativo de confirmação disponível (simulador)",
			IdentificadorFicheiro: "fake-confirm-202601.pdf",
		})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/pedido/entidade-empregadora/") && strings.HasSuffix(p, "/motivos"):
		writeJSON(w, http.StatusOK, []ss.MotivoPedido{{
			CodigoMotivo:         "M01",
			NomeMotivo:           "Regularização fora de prazo",
			DescricaoGeralMotivo: "Comunicação de remunerações após prazo declarativo",
			NumDocumentosAnexar:  1,
			Campos:               []ss.MotivoPedidoCampo{{CodigoCampo: "OBS", NomeCampo: "Observações", Obrigatorio: "S", TipoCampo: "TEXTO"}},
		}})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/eeaoc/pedido/entidade-empregadora/"):
		writeJSON(w, http.StatusOK, []ss.PedidoResumo{})
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/eeaoc/valores-remuneracao/entidade-empregadora/v2/"):
		s.handleEnviarRemuneracoes(w, r)
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/eeaoc/obrigacao-contributiva/entidade-empregadora/v2/") && strings.HasSuffix(p, "/confirmar"):
		s.mu.Lock()
		s.confirmed = true
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, ss.ConfirmacaoObrigacaoResponse{
			Codigo:   "CONFIRMACAO_OK",
			Mensagem: "Confirmação efetuada com sucesso (simulador local)",
		})
	case r.Method == http.MethodPost && p == "/ci/documento-pagamento/lista-valores-a-pagamento":
		writeJSON(w, http.StatusOK, ss.ValoresAPagamentoResponse{
			CodigoResultado: "1",
			ValorTotal:      1042.50,
			Ambitos: []ss.NaturezaDebito{{
				Nome:       "Contribuições - Entidade Empregadora",
				ValorTotal: 1042.50,
				DebitosAgrupadosList: []ss.DebitoAgrupado{{
					ID:        "11",
					Descricao: "Contribuições 2026-01",
					Valor:     1042.50,
					Total:     1042.50,
				}},
			}},
		})
	case r.Method == http.MethodGet && p == "/ci/documento-pagamento/consulta":
		s.mu.Lock()
		list := make([]ss.DocumentoPagamento, 0, len(s.docs))
		for _, d := range s.docs {
			list = append(list, d)
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, ss.ConsultaDocumentosPagamentoResponse{
			CodigoResultado: "1",
			Mensagem:        "Sucesso",
			Resultado:       list,
		})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/ci/comprovativos-pagamento/"):
		writeJSON(w, http.StatusOK, ss.ConsultaComprovativosPagamentoResponse{
			CodigoResultado: "1",
			Mensagem:        "Sucesso",
			Resultado: []ss.ComprovativoPagamento{{
				NISS:                      20000073112,
				DataPagamento:             "2026-01-19",
				NumeroDocumentoPagamento:  60569100,
				MensagemNaturezaPagamento: "Multibanco - O pagamento foi efetuado no multibanco na data 2026-01-19 com a referência 111222333 e a entidade 21056.",
				ValorPago:                 1042.50,
			}},
		})
	case r.Method == http.MethodPost && p == "/ci/documento-pagamento/pedido-emissao":
		s.handlePedirEmissao(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/ci/documento-pagamento/consulta-pedido/"):
		s.handleConsultarPedido(w, r)
	case r.Method == http.MethodPut && strings.HasPrefix(p, "/ci/documento-pagamento/"):
		s.handleCancelarDoc(w, r)
	case r.Method == http.MethodPost && p == "/qlf/tco/remuneracoes/permanentes/trabalhadores":
		writeJSON(w, http.StatusOK, ss.RemuneracoesPermanentesResponse{
			ExisteMaisResultados: false,
			Remuneracoes: []ss.RemuneracaoPermanente{{
				NISSTrabalhador:          11234567892,
				NomeTrabalhador:          "Maria Exemplo",
				DataComunicacao:          "2026-01-05",
				TipoRemuneracao:          "P",
				DescricaoTipoRemuneracao: "Remuneração base",
				DataInicio:               "2026-01-01",
				ValorRemuneracao:         1500.00,
			}},
		})
	case r.Method == http.MethodPost && p == "/qlf/tco/vinculos/pedido":
		var req ss.ComunicarVinculoRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "JSON inválido"})
			return
		}
		if issues := ss.CheckVinculo(req); len(issues) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": issues[0].Error()})
			return
		}
		s.mu.Lock()
		s.vinculos = append(s.vinculos, req)
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPut && p == "/qlf/tco/remuneracoes/permanentes/trabalhador":
		var req ss.ComunicarRemuneracoesPermanentesRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "JSON inválido"})
			return
		}
		if issues := ss.CheckRemuneracoesPermanentes(req); len(issues) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": issues[0].Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "message": "endpoint não encontrado no simulador"})
	}
}

func (s *Server) handleASCD(w http.ResponseWriter, r *http.Request) {
	var req ss.SituacaoContributivaRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"mensagem": "Pedido inválido"})
		return
	}
	if _, err := ss.FormatNISS(req.NISSSolicitante); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"mensagem": "O campo niss solicitante é inválido"})
		return
	}
	if _, err := ss.FormatNISS(req.NISSSolicitado); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"mensagem": "O campo niss solicitado é inválido"})
		return
	}
	writeJSON(w, http.StatusOK, ss.SituacaoContributivaResponse{
		Caminho:      fmt.Sprintf("/ptss/fraw/download/%d/20260201_dsc_simulador.pdf", req.NISSSolicitado),
		Regularizada: true,
	})
}

func (s *Server) handleAvisos(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []ss.Aviso{{
		Resumo:    "Simplificação do Ciclo Contributivo (simulador)",
		Descricao: "Os valores apurados do mês anterior encontram-se disponíveis para validação até dia 20.",
	}})
}

func (s *Server) handleAnual(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	ano := parts[len(parts)-1]
	writeJSON(w, http.StatusOK, ss.ValoresApuradosAnual{
		DataAdesao: "2026-01-01",
		ObrigacoesContributivas: []ss.HistoricoMensal{
			{AnoMes: ano + "01", TotalTrabalhadores: 2, Remuneracao: 3000.00, Obrigacao: 1042.50, Estado: "APURADO"},
			{AnoMes: ano + "02", TotalTrabalhadores: 2, Remuneracao: 3000.00, Obrigacao: 1042.50, Estado: "PREVISTO"},
		},
	})
}

func (s *Server) handleMensal(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	ym := parts[len(parts)-1]
	writeJSON(w, http.StatusOK, ss.ValoresApuradosMensal{
		AnoMes:             ym,
		TotalTrabalhadores: 2,
		TotalRemuneracao:   3000.00,
		TotalContribuicao:  1042.50,
		TotalReducao:       0,
		TotalObrigacao:     1042.50,
		Remuneracoes:       []ss.RemuneracaoMensal{{Natureza: "P", Remuneracao: 3000.00}},
		Contribuicoes:      []ss.ContribuicaoMensal{{Enquadramento: "Regime geral", Contribuicao: 1042.50}},
		Reducoes:           []ss.ReducaoMensal{},
	})
}

func (s *Server) handleTrabalhador(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 7 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "path inválido"})
		return
	}
	ym := parts[len(parts)-3]
	trab, _ := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	writeJSON(w, http.StatusOK, ss.ValoresApuradosTrabalhador{
		AnoMes:            ym,
		NISSTrabalhador:   trab,
		TotalRemuneracao:  1500.00,
		TotalContribuicao: 521.25,
		TotalObrigacao:    521.25,
		Remuneracoes: []ss.DetalheRemuneracaoTrabalhador{{
			DataInicio:   ym[:4] + "-" + ym[4:] + "-01",
			DataFim:      ym[:4] + "-" + ym[4:] + "-31",
			Natureza:     "P",
			Remuneracao:  1500.00,
			DiasTrabalho: 30,
			Origem:       "Seguranca_Social",
		}},
		Contribuicoes: []ss.DetalheContribuicaoTrabalhador{{
			DataInicio:        ym[:4] + "-" + ym[4:] + "-01",
			DataFim:           ym[:4] + "-" + ym[4:] + "-31",
			Enquadramento:     "Regime geral",
			ValorCotizacao:    165.00,
			TaxaCotizacao:     11.0,
			ValorContribuicao: 356.25,
			TaxaContribuicao:  23.75,
			Obrigacao:         521.25,
		}},
	})
}

func (s *Server) handleTrabalhadoresResumo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []ss.TrabalhadorObrigacaoMensal{
		{NISSTrabalhador: 11234567892, DiasTrabalho: 30, Remuneracao: 1500.00, Obrigacao: 521.25},
	})
}

func (s *Server) handleTrabalhadoresPage(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, ss.ValoresApuradosTrabalhadoresPage{
		DataVersao: "2026-02-01",
		ListaTrabalhadores: []ss.ValoresApuradosTrabalhadorResumo{{
			NISSTrabalhador:   11234567892,
			DiasTrabalho:      30,
			TotalRemuneracao:  1500.00,
			TotalContribuicao: 521.25,
			TotalObrigacao:    521.25,
		}},
		Metadados: &ss.MetadadosPaginacao{Pagina: 1, TotalPaginas: 1, TamPagina: 20, Total: 1},
	})
}

func (s *Server) handleComprovativosEntrega(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	out := append([]ss.ComprovativoEntrega(nil), s.remuneracoes...)
	s.mu.Unlock()
	if out == nil {
		out = []ss.ComprovativoEntrega{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleEnviarRemuneracoes(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	nissEE := parts[len(parts)-1]
	var req ss.EnviarRemuneracoesRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "JSON inválido"})
		return
	}
	if issues := ss.CheckRemuneracoes(nissEE, req.Valores); len(issues) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": issues[0].Error()})
		return
	}
	ee, _ := ss.ParseNISS(nissEE)
	var total float64
	for _, v := range req.Valores {
		total += v.Valor
	}
	s.mu.Lock()
	s.seq++
	id := fmt.Sprintf("fake-rem-%08d", s.seq)
	s.remuneracoes = append(s.remuneracoes, ss.ComprovativoEntrega{
		IdentificacaoComunicacao:    id,
		IdentificacaoComunicacaoPDF: id + "-pdf",
		NISSEE:                      ee,
		NISSEntrega:                 ee,
		DataComunicacao:             time.Now().UTC().Format("02/01/2006"),
		NumeroRegistos:              int64(len(req.Valores)),
		TotalValor:                  total,
	})
	s.mu.Unlock()
	writeJSON(w, http.StatusCreated, ss.EnviarRemuneracoesResponse{ComprovativoEntrega: id})
}

func (s *Server) handlePedirEmissao(w http.ResponseWriter, r *http.Request) {
	var req ss.PedidoEmissaoPagamentoRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"codigoResultado": "0", "mensagem": "JSON inválido"})
		return
	}
	if issues := ss.CheckPedidoEmissao(req); len(issues) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"codigoResultado": "9", "mensagem": issues[0].Error()})
		return
	}
	s.mu.Lock()
	s.seq++
	chave := s.seq
	docID := s.seq + 1000
	doc := ss.DocumentoPagamento{
		NISS:                     20000073112,
		Tipo:                     "Contribuições",
		Subtipo:                  ss.AmbitoLabel(req.Ambito),
		Descritivo:               fmt.Sprintf("Emissão simulador âmbito %d", req.Ambito),
		NumeroDocumentoPagamento: docID,
		DataValidade:             time.Now().AddDate(0, 0, 15).Format("2006-01-02"),
		Valor:                    1042.50,
		Referencia: ss.ReferenciaPagamento{
			Tesouraria: "S",
			Multibanco: &ss.PagamentoMultibanco{
				EntidadeMultibanco:   21056,
				ReferenciaMultibanco: fmt.Sprintf("%09d", docID%1000000000),
			},
		},
	}
	s.docs[docID] = doc
	s.pedidos[chave] = []ss.DocumentoPagamento{doc}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, ss.PedidoEmissaoPagamentoResponse{
		CodigoResultado: "1",
		Mensagem:        "Sucesso",
		Chave:           chave,
	})
}

func (s *Server) handleConsultarPedido(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	chave, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"codigoResultado": "13", "mensagem": "Chave inválida"})
		return
	}
	s.mu.Lock()
	docs, ok := s.pedidos[chave]
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"codigoResultado": "13", "mensagem": "Chave inválida"})
		return
	}
	writeJSON(w, http.StatusOK, ss.ConsultaPedidoEmissaoResponse{
		CodigoResultado: "1",
		Mensagem:        "Sucesso",
		Resultado:       docs,
	})
}

func (s *Server) handleCancelarDoc(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	id, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"codigoResultado": "17", "mensagem": "Identificador inválido"})
		return
	}
	s.mu.Lock()
	_, ok := s.docs[id]
	if ok {
		delete(s.docs, id)
	}
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"codigoResultado": "17", "mensagem": "Documento de pagamento inválido para cancelamento"})
		return
	}
	writeJSON(w, http.StatusOK, ss.CancelamentoDocumentoPagamentoResponse{
		CodigoResultado: "1",
		Mensagem:        "Documento cancelado com sucesso",
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
