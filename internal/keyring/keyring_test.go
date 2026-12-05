package keyring

import (
	"errors"
	"testing"
)

// useProvider swaps the package provider for the test and restores it after.
// No test in this package may run with a real OS backend installed.
func useProvider(t *testing.T, p Keyring) {
	t.Helper()
	old := provider
	provider = p
	t.Cleanup(func() { provider = old })
}

func useMock(t *testing.T) {
	t.Helper()
	old := provider
	MockInit()
	t.Cleanup(func() { provider = old })
}

func TestSetGetDelete(t *testing.T) {
	useMock(t)

	if _, err := Get("svc", "alice"); !errors.Is(err, ErrKeyringNotFound) {
		t.Fatalf("Get on empty store = %v, want ErrKeyringNotFound", err)
	}

	if err := Set("svc", "alice", "s3cret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := Get("svc", "alice")
	if err != nil || got != "s3cret" {
		t.Fatalf("Get = %q, %v; want s3cret, nil", got, err)
	}

	// Set replaces the secret of an existing user.
	if err := Set("svc", "alice", "rotated"); err != nil {
		t.Fatalf("Set again: %v", err)
	}
	if got, _ := Get("svc", "alice"); got != "rotated" {
		t.Fatalf("Get after overwrite = %q, want rotated", got)
	}

	if err := Delete("svc", "alice"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := Get("svc", "alice"); !errors.Is(err, ErrKeyringNotFound) {
		t.Fatalf("Get after Delete = %v, want ErrKeyringNotFound", err)
	}
	if err := Delete("svc", "alice"); !errors.Is(err, ErrKeyringNotFound) {
		t.Fatalf("second Delete = %v, want ErrKeyringNotFound", err)
	}
}

func TestEntriesAreScopedByServiceAndUser(t *testing.T) {
	useMock(t)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Set("svc-a", "alice", "a-alice"))
	must(Set("svc-a", "bob", "a-bob"))
	must(Set("svc-b", "alice", "b-alice"))

	tests := []struct{ service, user, want string }{
		{"svc-a", "alice", "a-alice"},
		{"svc-a", "bob", "a-bob"},
		{"svc-b", "alice", "b-alice"},
	}
	for _, tc := range tests {
		got, err := Get(tc.service, tc.user)
		if err != nil || got != tc.want {
			t.Errorf("Get(%q, %q) = %q, %v; want %q", tc.service, tc.user, got, err, tc.want)
		}
	}
	if _, err := Get("svc-b", "bob"); !errors.Is(err, ErrKeyringNotFound) {
		t.Errorf("Get(svc-b, bob) = %v, want ErrKeyringNotFound", err)
	}
}

func TestDeleteAllOnlyTouchesOneService(t *testing.T) {
	useMock(t)

	_ = Set("svc-a", "alice", "1")
	_ = Set("svc-a", "bob", "2")
	_ = Set("svc-b", "alice", "3")

	if err := DeleteAll("svc-a"); err != nil {
		t.Fatalf("DeleteAll: %v", err)
	}
	for _, user := range []string{"alice", "bob"} {
		if _, err := Get("svc-a", user); !errors.Is(err, ErrKeyringNotFound) {
			t.Errorf("Get(svc-a, %s) after DeleteAll = %v, want ErrKeyringNotFound", user, err)
		}
	}
	if got, err := Get("svc-b", "alice"); err != nil || got != "3" {
		t.Errorf("other service lost its secret: %q, %v", got, err)
	}

	// An unknown service is not an error.
	if err := DeleteAll("never-used"); err != nil {
		t.Errorf("DeleteAll on unknown service = %v, want nil", err)
	}
}

func TestSecretsAreStoredVerbatim(t *testing.T) {
	useMock(t)

	for _, secret := range []string{"", "multi\nline", "café ☃", `{"json":"value"}`} {
		if err := Set("svc", "u", secret); err != nil {
			t.Fatalf("Set(%q): %v", secret, err)
		}
		got, err := Get("svc", "u")
		if err != nil || got != secret {
			t.Errorf("Get after Set(%q) = %q, %v", secret, got, err)
		}
	}
}

// recorder is a Keyring that records the arguments of the last call and
// answers with a fixed error.
type recorder struct {
	err     error
	value   string
	service string
	user    string
	secret  string
	calls   []string
}

func (r *recorder) Set(service, user, secret string) error {
	r.calls = append(r.calls, "Set")
	r.service, r.user, r.secret = service, user, secret
	return r.err
}

func (r *recorder) Get(service, user string) (string, error) {
	r.calls = append(r.calls, "Get")
	r.service, r.user = service, user
	return r.value, r.err
}

func (r *recorder) Delete(service, user string) error {
	r.calls = append(r.calls, "Delete")
	r.service, r.user = service, user
	return r.err
}

func (r *recorder) DeleteAll(service string) error {
	r.calls = append(r.calls, "DeleteAll")
	r.service = service
	return r.err
}

func TestPublicFunctionsPassArgumentsToProvider(t *testing.T) {
	r := &recorder{value: "from-provider"}
	useProvider(t, r)

	if err := Set("my-service", "my-user", "my-secret"); err != nil {
		t.Fatal(err)
	}
	if r.service != "my-service" || r.user != "my-user" || r.secret != "my-secret" {
		t.Errorf("Set reached the provider as %q %q %q", r.service, r.user, r.secret)
	}

	got, err := Get("other-service", "other-user")
	if err != nil || got != "from-provider" {
		t.Errorf("Get = %q, %v", got, err)
	}
	if r.service != "other-service" || r.user != "other-user" {
		t.Errorf("Get reached the provider as %q %q", r.service, r.user)
	}

	if err := Delete("d-service", "d-user"); err != nil {
		t.Fatal(err)
	}
	if r.service != "d-service" || r.user != "d-user" {
		t.Errorf("Delete reached the provider as %q %q", r.service, r.user)
	}

	if err := DeleteAll("all-service"); err != nil {
		t.Fatal(err)
	}
	if r.service != "all-service" {
		t.Errorf("DeleteAll reached the provider as %q", r.service)
	}
}

func TestProviderErrorsAreReturnedUnchanged(t *testing.T) {
	for _, want := range []error{ErrKeyringNotFound, ErrSetDataTooBig, errors.New("backend down")} {
		useProvider(t, &recorder{err: want})

		if err := Set("s", "u", "x"); err != want {
			t.Errorf("Set error = %v, want %v", err, want)
		}
		if _, err := Get("s", "u"); err != want {
			t.Errorf("Get error = %v, want %v", err, want)
		}
		if err := Delete("s", "u"); err != want {
			t.Errorf("Delete error = %v, want %v", err, want)
		}
		if err := DeleteAll("s"); err != want {
			t.Errorf("DeleteAll error = %v, want %v", err, want)
		}
	}
}

func TestFallbackProviderRefusesEverything(t *testing.T) {
	useProvider(t, fallbackServiceProvider{})

	if err := Set("s", "u", "x"); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Errorf("Set = %v, want ErrUnsupportedPlatform", err)
	}
	if _, err := Get("s", "u"); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Errorf("Get = %v, want ErrUnsupportedPlatform", err)
	}
	if err := Delete("s", "u"); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Errorf("Delete = %v, want ErrUnsupportedPlatform", err)
	}
	if err := DeleteAll("s"); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Errorf("DeleteAll = %v, want ErrUnsupportedPlatform", err)
	}
}
