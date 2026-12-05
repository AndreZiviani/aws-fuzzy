package securestorage

import (
	"errors"
	"testing"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/keyring"
	"github.com/aws/aws-sdk-go-v2/aws"
)

// A profile and an sso-session with the same name used to overwrite each
// other in one keychain service. They must now live side by side.
func TestTokensAndCredentialsDoNotCollide(t *testing.T) {
	keyring.MockInit()
	tokens := NewSecureSSOTokenStorage()
	creds := NewSecureCredentialsStorage()
	regs := NewSecureClientRegistrationStorage()

	services := map[string]bool{}
	for _, s := range []SecureStorage{tokens.SecureStorage, creds.SecureStorage, regs.SecureStorage, NewSecureEKSTokenStorage().SecureStorage} {
		if services[s.serviceName()] {
			t.Fatalf("keychain service %s is shared", s.serviceName())
		}
		services[s.serviceName()] = true
	}

	const name = "corp"
	tok := SSOToken{AccessToken: "token", Expiry: time.Now().Add(time.Hour)}
	if err := tokens.Store(name, tok); err != nil {
		t.Fatal(err)
	}
	c := aws.Credentials{AccessKeyID: "ASIA", SecretAccessKey: "s", SessionToken: "t", CanExpire: true, Expires: time.Now().Add(time.Hour)}
	for _, key := range []string{name, ProfileKey(name), SSORoleKey(name, "111111111111", "admin"), MFASessionKey(name)} {
		if err := creds.Store(key, c); err != nil {
			t.Fatal(err)
		}
	}

	got, err := tokens.Get(name)
	if err != nil || got.AccessToken != "token" {
		t.Fatalf("token was overwritten: %+v, %v", got, err)
	}
	if _, ok := creds.Get(ProfileKey(name)); !ok {
		t.Error("profile credentials missing")
	}

	keys := map[string]bool{}
	for _, k := range []string{ProfileKey(name), SSORoleKey(name, "111111111111", "admin"), MFASessionKey(name), SSORoleKey(name, "111111111111", "admin2")} {
		if keys[k] {
			t.Errorf("credential key %s is reused", k)
		}
		keys[k] = true
	}
}

func TestCredentialsGetSkipsExpired(t *testing.T) {
	keyring.MockInit()
	creds := NewSecureCredentialsStorage()
	_ = creds.Store("k", aws.Credentials{AccessKeyID: "A", SecretAccessKey: "s", CanExpire: true, Expires: time.Now().Add(-time.Minute)})
	if _, ok := creds.Get("k"); ok {
		t.Error("expired credentials returned")
	}
	if _, ok := creds.Get("missing"); ok {
		t.Error("missing credentials returned")
	}
}

func TestTokenGetIgnoresForeignEntries(t *testing.T) {
	keyring.MockInit()
	tokens := NewSecureSSOTokenStorage()
	// an entry left by older versions, which stored role credentials here
	if err := tokens.SecureStorage.Store("dev", aws.Credentials{AccessKeyID: "ASIA"}); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Get("dev"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get on a credentials entry = %v, want ErrNotFound", err)
	}
}
