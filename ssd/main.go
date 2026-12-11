// Command ssd exposes Portugal's Segurança Social Direta PSi library
// (Simplificação do Ciclo Contributivo DL 127/2025, Conta Corrente, Vínculos, ASCD)
// as a local browser app with human confirmation, an HTTP API (OpenAPI 3.1/3.0.3),
// an MCP server, and a local PSi simulator.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/opengovpt/ss"
	"github.com/opengovpt/ss/ssd/internal/fake"
)

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cmd, args := "app", []string(nil)
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	ctx, stop := untilAskedToEnd(context.Background())
	defer stop()

	var err error
	switch cmd {
	case "app":
		err = runApp(ctx, log, args, os.Stderr)
	case "serve":
		err = serve(ctx, log, args)
	case "fake":
		err = runFake(ctx, log, args)
	case "openapi":
		err = openapi(args)
	case "mcp":
		err = stdio(ctx, args)
	case "version", "--version":
		fmt.Printf("ssd %s\n", version())
	case "help", "-h", "--help":
		fmt.Println("usage: ssd app | serve | fake | openapi | mcp | version")
	default:
		err = &exitError{code: 2, err: fmt.Errorf("unknown command %q: ssd app | serve | fake | openapi | mcp | version", cmd)}
	}
	if err != nil {
		code := 1
		var ee *exitError
		if errors.As(err, &ee) {
			code = ee.code
		}
		log.Error(err.Error())
		os.Exit(code)
	}
}

func untilAskedToEnd(ctx context.Context) (context.Context, context.CancelFunc) {
	asks := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		asks = append(asks, syscall.SIGHUP)
	}
	sctx, stop := signal.NotifyContext(ctx, asks...)
	go func() {
		<-sctx.Done()
		stop()
	}()
	return sctx, stop
}

func validateToken(name, token string) error {
	if len(token) < 24 {
		return fmt.Errorf("set %s to at least 24 characters (openssl rand -hex 24)", name)
	}
	if strings.TrimSpace(token) != token {
		return fmt.Errorf("%s must not start or end with whitespace", name)
	}
	distinct := map[rune]struct{}{}
	for _, r := range token {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s must not contain control characters", name)
		}
		distinct[r] = struct{}{}
	}
	if len(distinct) < 8 || isPeriodicToken(token) {
		return fmt.Errorf("%s is too weak (use openssl rand -hex 24)", name)
	}
	return nil
}

func isPeriodicToken(s string) bool {
	for p := 1; p <= len(s)/2 && p <= 8; p++ {
		if len(s)%p != 0 {
			continue
		}
		if strings.Repeat(s[:p], len(s)/p) == s {
			return true
		}
	}
	return false
}

func isProdPSiURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimRight(u.Hostname(), "."), "app.seg-social.pt")
}

func isQualityPSiURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimRight(u.Hostname(), "."), "extwww.seg-social.pt")
}

func validatePSiOverrides(env ss.Env, cleanURL string) error {
	if cleanURL == "" {
		return nil
	}
	if err := checkMCPURL(cleanURL); err != nil {
		return fmt.Errorf("PSi base URL %q: %w", cleanURL, err)
	}
	if env == ss.EnvQuality && isProdPSiURL(cleanURL) {
		return errors.New("refusing production Segurança Social host (app.seg-social.pt) under --env quality; pass --env prod explicitly")
	}
	if env == ss.EnvProd && (isLoopbackURL(cleanURL) || isQualityPSiURL(cleanURL)) {
		return errors.New("refusing to mix --env prod with a loopback or quality --psi override; use --env quality instead")
	}
	return nil
}

func readSecretFile(path string) (string, error) {
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if fi.Mode().Perm()&0o077 != 0 {
			return "", fmt.Errorf("secret file %q must not be group/world accessible (chmod 0600)", path)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

func serve(ctx context.Context, log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on (place TLS in front for non-loopback)")
	envName := fs.String("env", string(ss.EnvQuality), "Segurança Social PSi environment: quality (default) or prod")
	offline := fs.Bool("offline", false, "run offline NISS and remuneration validation tools only without PSi credentials")
	psiURL := fs.String("psi", "", "override Segurança Social PSi REST base URL (e.g. http://127.0.0.1:8081)")
	tokenFile := fs.String("token-file", "", "read reader bearer token from a 0600 file instead of SSD_TOKEN env var")
	approverFile := fs.String("approver-token-file", "", "read approver bearer token from a 0600 file instead of SSD_APPROVER_TOKEN env var")
	passFile := fs.String("password-file", "", "read Segurança Social password from a 0600 file instead of SS_PASSWORD env var")
	bearerFile := fs.String("bearer-token-file", "", "read optional Bearer token from a 0600 file instead of SS_BEARER_TOKEN env var")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("serve takes no positional arguments")}
	}
	env := ss.Env(*envName)
	if env != ss.EnvQuality && env != ss.EnvProd {
		return &exitError{code: 2, err: fmt.Errorf("unknown --env %q (use quality or prod)", *envName)}
	}
	cleanURL := strings.TrimRight(strings.TrimSpace(*psiURL), "/")
	if err := validatePSiOverrides(env, cleanURL); err != nil {
		return &exitError{code: 2, err: err}
	}

	reader := os.Getenv("SSD_TOKEN")
	approver := os.Getenv("SSD_APPROVER_TOKEN")
	niss := os.Getenv("SS_NISS")
	pass := os.Getenv("SS_PASSWORD")
	bearer := os.Getenv("SS_BEARER_TOKEN")
	for _, k := range []string{"SSD_TOKEN", "SSD_APPROVER_TOKEN", "SS_NISS", "SS_PASSWORD", "SS_BEARER_TOKEN"} {
		_ = os.Unsetenv(k)
	}
	loadFile := func(dst *string, path string) error {
		if path == "" {
			return nil
		}
		v, err := readSecretFile(path)
		if err != nil {
			return err
		}
		*dst = v
		return nil
	}
	if err := loadFile(&reader, *tokenFile); err != nil {
		return &exitError{code: 2, err: err}
	}
	if err := loadFile(&approver, *approverFile); err != nil {
		return &exitError{code: 2, err: err}
	}
	if err := loadFile(&pass, *passFile); err != nil {
		return &exitError{code: 2, err: err}
	}
	if err := loadFile(&bearer, *bearerFile); err != nil {
		return &exitError{code: 2, err: err}
	}

	if err := validateToken("SSD_TOKEN", reader); err != nil {
		return &exitError{code: 2, err: err}
	}
	if !*offline {
		if err := validateToken("SSD_APPROVER_TOKEN", approver); err != nil {
			return &exitError{code: 2, err: err}
		}
		if tokenMatch(reader, approver) {
			return &exitError{code: 2, err: errors.New("SSD_APPROVER_TOKEN must be different from SSD_TOKEN")}
		}
	} else if approver == "" {
		approver = secret()
	}

	var client *ss.Client
	if !*offline {
		var err error
		client, err = ss.NewClient(ss.Config{
			Env:         env,
			BaseURL:     cleanURL,
			NISS:        niss,
			Password:    pass,
			BearerToken: bearer,
		})
		if err != nil {
			return &exitError{code: 2, err: err}
		}
	}

	if host, _, err := net.SplitHostPort(*addr); err != nil || !loopback(host) {
		log.Warn("binding non-loopback address over plain HTTP; place TLS in front for remote callers", "addr", *addr)
	}
	s, h := newService(client, env, niss, reader, approver, log)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	return serveOn(ctx, log, ln, h, s.waitInFlight)
}

func runFake(ctx context.Context, log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("fake", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8081", "address for the local Segurança Social PSi simulator (loopback only)")
	niss := fs.String("niss", "", "optional required 11-digit NISS (empty accepts any valid NISS)")
	pass := fs.String("pass", "", "optional required password")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("fake takes no positional arguments")}
	}
	if host, _, err := net.SplitHostPort(*addr); err != nil || !loopback(host) {
		return &exitError{code: 2, err: errors.New("ssd fake listens on loopback addresses only")}
	}
	if *niss != "" {
		if err := ss.ValidateNISS(*niss); err != nil {
			return &exitError{code: 2, err: fmt.Errorf("invalid --niss: %w", err)}
		}
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	log.Info("Segurança Social PSi local simulator listening", "addr", ln.Addr().String())
	return serveOn(ctx, log, ln, fake.New(*niss, *pass).Handler(), nil)
}

func withWriteDeadlines(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Apply a 75s write deadline on normal endpoints while leaving long-lived MCP SSE streams unbounded.
		if !(r.URL.Path == "/mcp" && (r.Method == http.MethodGet || r.Header.Get("Mcp-Method") == "subscriptions/listen")) {
			rc := http.NewResponseController(w)
			_ = rc.SetWriteDeadline(time.Now().Add(submitTimeout + 15*time.Second))
			defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
		}
		next.ServeHTTP(w, r)
	})
}

func serveOn(ctx context.Context, log *slog.Logger, ln net.Listener, h http.Handler, waitInFlight func(time.Duration)) error {
	srv := &http.Server{
		Handler:           withWriteDeadlines(h),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), submitTimeout+5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
		if waitInFlight != nil {
			waitInFlight(submitTimeout)
		}
	}()
	log.Info("listening", "addr", ln.Addr().String())
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func openapi(args []string) error {
	fs := flag.NewFlagSet("openapi", flag.ExitOnError)
	v30 := fs.Bool("3.0", false, "write OpenAPI 3.0.3 instead of 3.1")
	server := fs.String("server", "", "ssd's public URL for the OpenAPI servers block")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return &exitError{code: 2, err: errors.New("openapi takes no positional arguments")}
	}
	s, _ := newService(nil, ss.EnvQuality, "", "reader", "approver", slog.New(slog.DiscardHandler))
	if *server != "" {
		s.api.OpenAPI().Servers = []*huma.Server{{URL: *server}}
	}
	var b []byte
	var err error
	if *v30 {
		b, err = s.api.OpenAPI().Downgrade()
	} else {
		b, err = json.Marshal(s.api.OpenAPI())
	}
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	_, err = os.Stdout.Write(out.Bytes())
	return err
}
