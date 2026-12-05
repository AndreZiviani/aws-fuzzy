package sso

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	"github.com/AndreZiviani/aws-fuzzy/internal/keyring"
	"github.com/AndreZiviani/aws-fuzzy/internal/securestorage"
)

const statusConfig = `[sso-session alpha]
sso_start_url = https://example-alpha.awsapps.com/start
sso_region = sa-east-1

[sso-session beta]
sso_start_url = https://example-beta.awsapps.com/start
sso_region = us-east-1

[sso-session gamma]
sso_start_url = https://example-gamma.awsapps.com/start
sso_region = us-east-1
`

func testTokenManager(t *testing.T, login func(context.Context, *awsprofile.Session) (*securestorage.SSOToken, error)) *awsprofile.TokenManager {
	t.Helper()
	keyring.MockInit()
	return &awsprofile.TokenManager{
		Store:   securestorage.NewSecureSSOTokenStorage(),
		LockDir: filepath.Join(t.TempDir(), "locks"),
		Login:   login,
		Refresh: func(ctx context.Context, tok securestorage.SSOToken) (*securestorage.SSOToken, error) {
			t.Error("unexpected refresh")
			return nil, context.Canceled
		},
		Now: time.Now,
	}
}

func TestStatusNeverRefreshesOrLogsIn(t *testing.T) {
	cfg, _ := loadTestConfig(t, statusConfig)
	tm := testTokenManager(t, func(ctx context.Context, s *awsprofile.Session) (*securestorage.SSOToken, error) {
		t.Error("unexpected login")
		return nil, context.Canceled
	})
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	rt := "refresh"
	// alpha: stale enough that Token would refresh it; beta: expired, no refresh token
	_ = tm.Store.Store("alpha", securestorage.SSOToken{AccessToken: "a", Expiry: now.Add(time.Minute), RefreshToken: &rt, Region: "sa-east-1"})
	_ = tm.Store.Store("beta", securestorage.SSOToken{AccessToken: "b", Expiry: now.Add(-time.Hour)})

	var out strings.Builder
	if err := writeStatus(&out, cfg, tm, now); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines:\n%s", len(lines), out.String())
	}
	check := func(line string, want ...string) {
		t.Helper()
		f := strings.Fields(line)
		if len(f) != 4 || f[0] != want[0] || f[1] != want[1] || f[3] != want[2] {
			t.Errorf("row %q, want %v", line, want)
		}
	}
	check(lines[1], "alpha", "valid", "yes")
	check(lines[2], "beta", "expired", "no")
	check(lines[3], "gamma", "none", "no")
	if !strings.Contains(lines[1], now.Add(time.Minute).Local().Format(time.RFC3339)) {
		t.Errorf("alpha row lacks its expiry: %q", lines[1])
	}

	// the stored tokens are untouched
	if tok, _ := tm.Store.Get("alpha"); tok.AccessToken != "a" {
		t.Error("status changed the alpha token")
	}
}

func TestLoginSessionsSharesOneLoginPerSession(t *testing.T) {
	cfg, _ := loadTestConfig(t, statusConfig)
	var mu sync.Mutex
	logins := map[string]int{}
	tm := testTokenManager(t, func(ctx context.Context, s *awsprofile.Session) (*securestorage.SSOToken, error) {
		mu.Lock()
		logins[s.Name]++
		mu.Unlock()
		time.Sleep(100 * time.Millisecond)
		return &securestorage.SSOToken{AccessToken: "tok-" + s.Name, Expiry: time.Now().Add(time.Hour), Region: s.Region}, nil
	})

	// two concurrent `login --all` runs
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out strings.Builder
			if err := loginSessions(context.Background(), &out, cfg, tm, cfg.SessionNames); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for _, s := range cfg.SessionNames {
		if logins[s] != 1 {
			t.Errorf("sso-session %s: %d logins, want 1", s, logins[s])
		}
	}

	var out strings.Builder
	err := loginSessions(context.Background(), &out, cfg, tm, []string{"alpha", "missing"})
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("error = %v, want one about the missing session", err)
	}
	if !strings.Contains(out.String(), "sso-session alpha: logged in") {
		t.Errorf("output %q", out.String())
	}
	if logins["alpha"] != 1 {
		t.Error("a valid token triggered another login")
	}
}

func TestSessionLoginFlags(t *testing.T) {
	for _, l := range []SessionLogin{{}, {Session: "a", All: true}} {
		if err := l.Execute(context.Background()); err == nil {
			t.Errorf("%+v: no error", l)
		}
	}
}
