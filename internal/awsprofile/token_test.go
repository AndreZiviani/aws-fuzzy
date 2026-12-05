package awsprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/securestorage"
)

// fileTokenStore keeps tokens in JSON files, so separate processes share it
// the way they share the keychain.
type fileTokenStore struct{ dir string }

func (f fileTokenStore) path(s string) string { return filepath.Join(f.dir, s+".json") }

func (f fileTokenStore) Get(s string) (*securestorage.SSOToken, error) {
	b, err := os.ReadFile(f.path(s))
	if errors.Is(err, os.ErrNotExist) {
		return nil, securestorage.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var t securestorage.SSOToken
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (f fileTokenStore) Store(s string, t securestorage.SSOToken) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	tmp := f.path(s) + fmt.Sprint(os.Getpid())
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path(s))
}

func (f fileTokenStore) Clear(s string) error { return os.Remove(f.path(s)) }

// countingManager returns a TokenManager whose login and refresh append a
// line to counterFile and take a moment, as a browser login would.
func countingManager(dir, counterFile string) *TokenManager {
	record := func(what string) {
		f, err := os.OpenFile(counterFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintln(f, what)
			_ = f.Close()
		}
		time.Sleep(200 * time.Millisecond)
	}
	return &TokenManager{
		Store:   fileTokenStore{dir: dir},
		LockDir: filepath.Join(dir, "locks"),
		Login: func(ctx context.Context, s *Session) (*securestorage.SSOToken, error) {
			record("login")
			rt := "refresh-1"
			return &securestorage.SSOToken{AccessToken: "token-login", Expiry: time.Now().Add(time.Hour), Region: s.Region, RefreshToken: &rt}, nil
		},
		Refresh: func(ctx context.Context, t securestorage.SSOToken) (*securestorage.SSOToken, error) {
			record("refresh")
			rt := "refresh-2"
			return &securestorage.SSOToken{AccessToken: "token-refreshed", Expiry: time.Now().Add(time.Hour), Region: t.Region, RefreshToken: &rt}, nil
		},
		Now: time.Now,
	}
}

func readCounter(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

var testSession = &Session{Name: "corp", StartURL: "https://example-corp.awsapps.com/start", Region: "sa-east-1"}

func TestTokenConcurrentCallersLogInOnce(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter")
	m := countingManager(dir, counter)

	const n = 10
	var wg sync.WaitGroup
	var failures atomic.Int32
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := m.Token(context.Background(), testSession)
			if err != nil || tok.AccessToken != "token-login" {
				failures.Add(1)
			}
		}()
	}
	wg.Wait()
	if failures.Load() != 0 {
		t.Fatalf("%d callers did not get the token", failures.Load())
	}
	if got := readCounter(t, counter); len(got) != 1 || got[0] != "login" {
		t.Fatalf("calls = %v, want one login", got)
	}
}

func TestTokenConcurrentProcessesLogInOnce(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter")

	const n = 5
	cmds := make([]*exec.Cmd, n)
	for i := range n {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTokenChildHelper$")
		cmd.Env = append(os.Environ(), "TOKEN_CHILD_DIR="+dir)
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[i] = cmd
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("child failed: %v", err)
		}
	}
	if got := readCounter(t, counter); len(got) != 1 || got[0] != "login" {
		t.Fatalf("calls = %v, want one login across %d processes", got, n)
	}
}

func TestTokenChildHelper(t *testing.T) {
	dir := os.Getenv("TOKEN_CHILD_DIR")
	if dir == "" {
		t.Skip("helper for TestTokenConcurrentProcessesLogInOnce")
	}
	m := countingManager(dir, filepath.Join(dir, "counter"))
	tok, err := m.Token(context.Background(), testSession)
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "token-login" {
		t.Fatalf("got token %q", tok.AccessToken)
	}
}

func storeToken(t *testing.T, m *TokenManager, expiresIn time.Duration, refresh bool) {
	t.Helper()
	tok := securestorage.SSOToken{AccessToken: "token-old", Expiry: time.Now().Add(expiresIn), Region: "sa-east-1", ClientID: "c", ClientSecret: "s"}
	if refresh {
		rt := "refresh-0"
		tok.RefreshToken = &rt
	}
	if err := m.Store.Store(testSession.Name, tok); err != nil {
		t.Fatal(err)
	}
}

func TestTokenConcurrentCallersRefreshOnce(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter")
	m := countingManager(dir, counter)
	storeToken(t, m, time.Minute, true) // inside the refresh buffer

	const n = 10
	var wg sync.WaitGroup
	tokens := make(chan string, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := m.Token(context.Background(), testSession)
			if err == nil {
				tokens <- tok.AccessToken
			}
		}()
	}
	wg.Wait()
	close(tokens)
	for tok := range tokens {
		if tok != "token-refreshed" {
			t.Errorf("caller got %q", tok)
		}
	}
	if got := readCounter(t, counter); len(got) != 1 || got[0] != "refresh" {
		t.Fatalf("calls = %v, want one refresh", got)
	}
}

func TestTokenStates(t *testing.T) {
	failingRefresh := func(ctx context.Context, tok securestorage.SSOToken) (*securestorage.SSOToken, error) {
		return nil, errors.New("network down")
	}
	tests := []struct {
		name      string
		expiresIn time.Duration
		refresh   bool
		failing   bool
		want      string
		calls     []string
	}{
		{name: "fresh token is used as is", expiresIn: time.Hour, refresh: true, want: "token-old"},
		{name: "stale token is refreshed", expiresIn: time.Minute, refresh: true, want: "token-refreshed", calls: []string{"refresh"}},
		{name: "expired token is refreshed", expiresIn: -time.Minute, refresh: true, want: "token-refreshed", calls: []string{"refresh"}},
		{name: "stale token without refresh token is still used", expiresIn: time.Minute, want: "token-old"},
		{name: "expired token without refresh token logs in", expiresIn: -time.Minute, want: "token-login", calls: []string{"login"}},
		{name: "stale token survives a failed refresh", expiresIn: time.Minute, refresh: true, failing: true, want: "token-old"},
		{name: "expired token with a failed refresh logs in", expiresIn: -time.Minute, refresh: true, failing: true, want: "token-login", calls: []string{"login"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			counter := filepath.Join(dir, "counter")
			m := countingManager(dir, counter)
			if tt.failing {
				m.Refresh = failingRefresh
			}
			storeToken(t, m, tt.expiresIn, tt.refresh)
			tok, err := m.Token(context.Background(), testSession)
			if err != nil {
				t.Fatal(err)
			}
			if tok.AccessToken != tt.want {
				t.Errorf("token = %q, want %q", tok.AccessToken, tt.want)
			}
			if got := readCounter(t, counter); strings.Join(got, ",") != strings.Join(tt.calls, ",") {
				t.Errorf("calls = %v, want %v", got, tt.calls)
			}
			stored, _ := m.Store.Get(testSession.Name)
			if stored == nil || stored.AccessToken != tt.want {
				t.Errorf("stored token = %+v, want %q", stored, tt.want)
			}
		})
	}
}

func TestTokenExpiredRegistrationSkipsRefresh(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter")
	m := countingManager(dir, counter)
	rt := "refresh-0"
	_ = m.Store.Store(testSession.Name, securestorage.SSOToken{
		AccessToken: "token-old", Expiry: time.Now().Add(-time.Minute), Region: "sa-east-1",
		RefreshToken: &rt, RegistrationExpiresAt: time.Now().Add(-time.Hour),
	})
	tok, err := m.Token(context.Background(), testSession)
	if err != nil || tok.AccessToken != "token-login" {
		t.Fatalf("Token = %+v, %v", tok, err)
	}
	if got := readCounter(t, counter); strings.Join(got, ",") != "login" {
		t.Errorf("calls = %v, want only a login", got)
	}
}

func TestLockPathSeparatesSessions(t *testing.T) {
	m := &TokenManager{LockDir: "/locks"}
	a, b := m.LockPath("a b"), m.LockPath("a_b")
	if a == b {
		t.Errorf("sessions share lock file %s", a)
	}
	if filepath.Dir(a) != "/locks" {
		t.Errorf("lock %s outside the lock dir", a)
	}
}
