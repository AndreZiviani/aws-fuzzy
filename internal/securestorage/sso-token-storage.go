package securestorage

import (
	"time"
)

// SSOTokensSecureStorage holds IAM Identity Center access tokens, keyed by
// sso-session name.
type SSOTokensSecureStorage struct {
	SecureStorage SecureStorage
}

func NewSecureSSOTokenStorage() SSOTokensSecureStorage {
	return SSOTokensSecureStorage{
		SecureStorage: SecureStorage{
			StoragePrefix: "aws-fuzzy",
			StorageSuffix: "-sso-tokens",
		},
	}
}

type SSOToken struct {
	AccessToken           string    `json:"accessToken"`
	Expiry                time.Time `json:"expiry"`
	ClientID              string    `json:"clientId,omitempty"`
	ClientSecret          string    `json:"clientSecret,omitempty"`
	RegistrationExpiresAt time.Time `json:"registrationExpiresAt,omitempty"`
	Region                string    `json:"region,omitempty"`
	RefreshToken          *string   `json:"refreshToken,omitempty"`
}

// HasRefreshToken reports whether the token carries a non-empty refresh token.
func (t SSOToken) HasRefreshToken() bool {
	return t.RefreshToken != nil && *t.RefreshToken != ""
}

// ScopeAccountAccess is the OAuth scope required for SSO account access and refresh tokens.
const ScopeAccountAccess = "sso:account:access"

// Get returns the stored token for a session, or ErrNotFound. An entry
// without an access token (for example a stale entry of another kind) is
// reported as ErrNotFound.
func (s SSOTokensSecureStorage) Get(session string) (*SSOToken, error) {
	var t SSOToken
	if err := s.SecureStorage.Retrieve(session, &t); err != nil {
		return nil, err
	}
	if t.AccessToken == "" {
		return nil, ErrNotFound
	}
	return &t, nil
}

func (s SSOTokensSecureStorage) Store(session string, t SSOToken) error {
	return s.SecureStorage.Store(session, t)
}

func (s SSOTokensSecureStorage) Clear(session string) error {
	return s.SecureStorage.Clear(session)
}
