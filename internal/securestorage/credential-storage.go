package securestorage

import (
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// CredentialsSecureStorage caches temporary AWS credentials. It uses its own
// keychain service, so its keys never collide with SSO tokens, which are
// keyed by sso-session name.
type CredentialsSecureStorage struct {
	SecureStorage SecureStorage
}

func NewSecureCredentialsStorage() CredentialsSecureStorage {
	return CredentialsSecureStorage{
		SecureStorage: SecureStorage{
			StoragePrefix: "aws-fuzzy",
			StorageSuffix: "-role-credentials",
		},
	}
}

// SSORoleKey is the cache key of the role credentials for an IAM Identity
// Center (session, account, role) triple.
func SSORoleKey(session, account, role string) string {
	return "sso/" + strings.Join([]string{session, account, role}, "/")
}

// ProfileKey is the cache key of the credentials resolved for a profile that
// is not an IAM Identity Center profile.
func ProfileKey(profile string) string {
	return "profile/" + profile
}

// MFASessionKey is the cache key of the MFA-authenticated session token
// obtained with the static keys of a profile.
func MFASessionKey(profile string) string {
	return "mfa-session/" + profile
}

// Get returns cached credentials that are present and not expired.
func (s CredentialsSecureStorage) Get(key string) (aws.Credentials, bool) {
	var c aws.Credentials
	if err := s.SecureStorage.Retrieve(key, &c); err != nil {
		return aws.Credentials{}, false
	}
	if !c.HasKeys() || c.Expired() {
		return aws.Credentials{}, false
	}
	return c, true
}

func (s CredentialsSecureStorage) Store(key string, c aws.Credentials) error {
	return s.SecureStorage.Store(key, c)
}

func (s CredentialsSecureStorage) Clear(key string) error {
	return s.SecureStorage.Clear(key)
}
