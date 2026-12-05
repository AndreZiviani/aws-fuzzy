package keyring

import "sync"

// mockProvider is an in-memory keyring used by tests so they never touch the
// real OS keychain.
type mockProvider struct {
	mu      sync.Mutex
	secrets map[string]map[string]string
}

// MockInit replaces the OS keyring with an empty in-memory store for the rest
// of the process. Call it from tests only.
func MockInit() {
	provider = &mockProvider{secrets: map[string]map[string]string{}}
}

func (m *mockProvider) Set(service, user, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.secrets[service] == nil {
		m.secrets[service] = map[string]string{}
	}
	m.secrets[service][user] = secret
	return nil
}

func (m *mockProvider) Get(service, user string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.secrets[service][user]
	if !ok {
		return "", ErrKeyringNotFound
	}
	return v, nil
}

func (m *mockProvider) Delete(service, user string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.secrets[service][user]; !ok {
		return ErrKeyringNotFound
	}
	delete(m.secrets[service], user)
	return nil
}

func (m *mockProvider) DeleteAll(service string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.secrets, service)
	return nil
}
