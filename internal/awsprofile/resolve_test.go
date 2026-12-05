package awsprofile

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/securestorage"
	"github.com/aws/aws-sdk-go-v2/aws"
)

func newTestResolver(t *testing.T) *Resolver {
	t.Helper()
	dir := t.TempDir()
	return &Resolver{
		Tokens: &TokenManager{
			Store:   securestorage.NewSecureSSOTokenStorage(),
			LockDir: filepath.Join(dir, "locks"),
			Login: func(ctx context.Context, s *Session) (*securestorage.SSOToken, error) {
				t.Fatalf("unexpected login to %s", s.Name)
				return nil, nil
			},
			Refresh: func(ctx context.Context, tok securestorage.SSOToken) (*securestorage.SSOToken, error) {
				t.Fatal("unexpected refresh")
				return nil, nil
			},
			Now: time.Now,
		},
		Cache: securestorage.NewSecureCredentialsStorage(),
	}
}

func TestSSOCredentialsCacheHitNeedsNoConfig(t *testing.T) {
	dir := testEnv(t, "", "")
	// no config file at all: a cache hit must not need the sso-session
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "missing"))
	r := newTestResolver(t)

	target := SSOTarget{"corp", "111111111111", "admin"}
	want := aws.Credentials{AccessKeyID: "ASIAEXAMPLE", SecretAccessKey: "s", SessionToken: "t", CanExpire: true, Expires: time.Now().Add(time.Hour).Round(0)}
	if err := r.Cache.Store(securestorage.SSORoleKey(target.Session, target.Account, target.Role), want); err != nil {
		t.Fatal(err)
	}
	got, err := r.SSOCredentials(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessKeyID != want.AccessKeyID || !got.Expires.Equal(want.Expires) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if r.cfg != nil {
		t.Error("the config file was loaded for a cache hit")
	}
}

func TestProfileCredentialsUsesTripleCache(t *testing.T) {
	testEnv(t, mixedConfig, mixedCredentials)
	r := newTestResolver(t)
	want := aws.Credentials{AccessKeyID: "ASIADEV", SecretAccessKey: "s", SessionToken: "t", CanExpire: true, Expires: time.Now().Add(time.Hour)}
	_ = r.Cache.Store(securestorage.SSORoleKey("corp", "111111111111", "admin"), want)

	got, err := r.ProfileCredentials(context.Background(), "dev")
	if err != nil || got.AccessKeyID != "ASIADEV" {
		t.Fatalf("got %+v, %v", got, err)
	}

	// --no-cache drops the entry and goes to AWS, which here means a login
	r.NoCache = true
	r.Tokens.Login = func(ctx context.Context, s *Session) (*securestorage.SSOToken, error) {
		return nil, errors.New("login attempted")
	}
	if _, err := r.ProfileCredentials(context.Background(), "dev"); err == nil || !strings.Contains(err.Error(), "login attempted") {
		t.Fatalf("NoCache did not bypass the cache: %v", err)
	}
	if _, ok := r.Cache.Get(securestorage.SSORoleKey("corp", "111111111111", "admin")); ok {
		t.Error("NoCache left the cached entry in place")
	}
}

func TestProfileCredentialsStaticKeys(t *testing.T) {
	testEnv(t, mixedConfig, mixedCredentials)
	r := newTestResolver(t)

	got, err := r.ProfileCredentials(context.Background(), "static")
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessKeyID != "AKIAEXAMPLEEXAMPLE02" {
		t.Errorf("got key %q", got.AccessKeyID)
	}
	if _, ok := r.Cache.Get(securestorage.ProfileKey("static")); ok {
		t.Error("long-term keys were copied into the keychain cache")
	}
}

func TestProfileCredentialsErrors(t *testing.T) {
	testEnv(t, mixedConfig+`
[profile self]
credential_process = aws-fuzzy sso credential-process --profile loop

[profile loop]
credential_process = aws-fuzzy sso credential-process --profile self
`, mixedCredentials)
	r := newTestResolver(t)
	ctx := context.Background()

	if _, err := r.ProfileCredentials(ctx, "old"); !errors.Is(err, ErrOldFormat) {
		t.Errorf("old: %v", err)
	}
	if _, err := r.ProfileCredentials(ctx, "partial"); err == nil {
		t.Error("partial: no error")
	}
	if _, err := r.ProfileCredentials(ctx, "nope"); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("nope: %v", err)
	}
	if _, err := r.ProfileCredentials(ctx, "self"); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Errorf("alias cycle: %v", err)
	}
}

func TestProfileCredentialsAliasFollowsTarget(t *testing.T) {
	testEnv(t, mixedConfig, mixedCredentials)
	r := newTestResolver(t)
	want := aws.Credentials{AccessKeyID: "ASIACHAIN", SecretAccessKey: "s", SessionToken: "t", CanExpire: true, Expires: time.Now().Add(time.Hour)}
	_ = r.Cache.Store(securestorage.ProfileKey("chain"), want)

	got, err := r.ProfileCredentials(context.Background(), "wrapper")
	if err != nil || got.AccessKeyID != "ASIACHAIN" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestMFATokenProvider(t *testing.T) {
	var out strings.Builder
	r := &Resolver{MFAToken: "123456", MFAInput: strings.NewReader("654321\n"), MFAOutput: &out}
	p := r.mfaTokenProvider("arn:aws:iam::555555555555:mfa/someone")
	if got, _ := p(); got != "123456" {
		t.Errorf("first answer %q, want the --token value", got)
	}
	if got, _ := p(); got != "654321" {
		t.Errorf("second answer %q, want the typed value", got)
	}
	if !strings.Contains(out.String(), "MFA token for arn:aws:iam::555555555555:mfa/someone") {
		t.Errorf("prompt was %q", out.String())
	}
}
