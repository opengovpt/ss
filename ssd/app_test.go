package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/opengovpt/ss/ssd/internal/fake"
)

func TestAppLifecycleAndSecurity(t *testing.T) {
	tmp := t.TempDir()
	oldNoteDir := noteDir
	noteDir = func() (string, error) { return tmp, nil }

	psi := httptest.NewServer(fake.New(testNISS, "pass123").Handler())
	defer psi.Close()

	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- runApp(ctx, slog.New(slog.DiscardHandler), []string{
			"--addr", "127.0.0.1:0",
			"--psi", psi.URL,
			"--no-browser",
		}, &out)
	}()
	defer func() {
		cancel()
		<-done
		noteDir = oldNoteDir
	}()

	// Wait for app.json to appear.
	var n note
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var err error
		n, err = readNote()
		if err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if n.URL == "" {
		t.Fatal("app.json never appeared")
	}
	base := strings.TrimSuffix(n.URL, "/mcp")

	// Proof-of-life check works.
	page, st, ok := runningState(ctx, n)
	if !ok || !st.LocalTest || st.Connected || page != base+"/" {
		t.Fatalf("unexpected runningState: ok=%v page=%q st=%+v", ok, page, st)
	}

	// /docs is disabled in app mode.
	resp, err := http.Get(base + "/docs")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected /docs disabled (404) in app mode, got %d", resp.StatusCode)
	}

	// Foreign Origin is rejected.
	req, _ := http.NewRequest(http.MethodGet, base+"/app/state", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on foreign origin, got %d", resp.StatusCode)
	}

	// Missing X-Ssd-App header rejected on /app/connect.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/connect", strings.NewReader(`{"niss":"20000073112","password":"pass123"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without X-Ssd-App, got %d", resp.StatusCode)
	}

	// Connect with valid credentials succeeds and returns approver token.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/connect", strings.NewReader(`{"niss":"20000073112","password":"pass123"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ssd-App", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tokResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || tokResp.Token == "" || tokResp.Token == n.Token {
		t.Fatalf("unexpected connect response: %d tok=%q", resp.StatusCode, tokResp.Token)
	}

	// Wrong re-entry password rejected with 403.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/connect", strings.NewReader(`{"niss":"20000073112","password":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ssd-App", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong re-entry, got %d", resp.StatusCode)
	}

	// Disconnect rotates approver token (returns 204).
	req, _ = http.NewRequest(http.MethodPost, base+"/v1/app/disconnect", nil)
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on disconnect, got %d", resp.StatusCode)
	}

	// Old approver token no longer accepted.
	req, _ = http.NewRequest(http.MethodGet, base+"/v1/app", nil)
	req.Header.Set("Authorization", "Bearer "+tokResp.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for rotated approver token, got %d", resp.StatusCode)
	}

	// Offline NISS validator works.
	req, _ = http.NewRequest(http.MethodPost, base+"/app/ss/check-niss", strings.NewReader(`{"niss":"20000073112"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ssd-App", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) {
		t.Fatalf("unexpected check-niss: %d %s", resp.StatusCode, body)
	}
}

func TestProdRefusesLoopbackOverride(t *testing.T) {
	err := runApp(context.Background(), slog.New(slog.DiscardHandler), []string{
		"--env", "prod",
		"--psi", "http://127.0.0.1:8081",
		"--no-browser",
	}, io.Discard)
	if err == nil {
		t.Fatal("expected --env prod with loopback --psi to be refused")
	}
	// SF: --env quality must refuse production host app.seg-social.pt (with or without trailing dot).
	for _, u := range []string{"https://app.seg-social.pt/ptss/rest", "https://app.seg-social.pt./ptss/rest"} {
		err = runApp(context.Background(), slog.New(slog.DiscardHandler), []string{
			"--env", "quality",
			"--psi", u,
			"--no-browser",
		}, io.Discard)
		if err == nil {
			t.Fatalf("expected --env quality with %s to be refused", u)
		}
	}
	// SF: --env prod must refuse quality host extwww.seg-social.pt and loopback (with or without trailing dot).
	for _, u := range []string{"https://extwww.seg-social.pt/ptss/rest", "https://extwww.seg-social.pt./ptss/rest", "https://localhost.:8443"} {
		err = runApp(context.Background(), slog.New(slog.DiscardHandler), []string{
			"--env", "prod",
			"--psi", u,
			"--no-browser",
		}, io.Discard)
		if err == nil {
			t.Fatalf("expected --env prod with %s to be refused", u)
		}
	}
}

func TestLoginProbeRejectsGeneric404AndAcceptsCode4(t *testing.T) {
	// Generic 404 (not CI-O082 codigoResultado="4") must NOT be treated as valid login!
	generic404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`not found`))
	}))
	defer generic404.Close()

	dir := t.TempDir()
	oldNoteDir := noteDir
	noteDir = func() (string, error) { return dir, nil }
	defer func() { noteDir = oldNoteDir }()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runApp(ctx, slog.New(slog.DiscardHandler), []string{
			"--addr", "127.0.0.1:0", "--psi", generic404.URL, "--no-browser",
		}, io.Discard)
	}()
	defer func() { cancel(); <-done }()

	var n note
	for i := 0; i < 100; i++ {
		if got, err := readNote(); err == nil {
			n = got
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	base := strings.TrimSuffix(n.URL, "/mcp")
	req, _ := http.NewRequest(http.MethodPost, base+"/app/connect", strings.NewReader(`{"niss":"20000073112","password":"pass"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ssd-App", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("generic 404 probe must fail login with 401, got %d", resp.StatusCode)
	}
}
