package awsprofile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/afconfig"
	"github.com/AndreZiviani/aws-fuzzy/internal/filelock"
	"github.com/AndreZiviani/aws-fuzzy/internal/securestorage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"
	"github.com/common-fate/clio"
)

const (
	// tokenRefreshBuffer is how early before expiry a token is refreshed,
	// avoiding failures at the expiry boundary.
	tokenRefreshBuffer = 5 * time.Minute

	// lockTimeout bounds the wait for another process that is logging in.
	// It is longer than the PKCE callback timeout plus the device code
	// polling timeout, so a waiting caller outlasts a slow login.
	lockTimeout = 10 * time.Minute
)

// TokenStore is where SSO tokens are kept, keyed by sso-session name.
type TokenStore interface {
	Get(session string) (*securestorage.SSOToken, error)
	Store(session string, t securestorage.SSOToken) error
	Clear(session string) error
}

// TokenManager returns a valid IAM Identity Center access token for a
// session, refreshing or logging in when needed. Refresh and login run under
// a per-session file lock, so concurrent callers share one of each.
type TokenManager struct {
	Store TokenStore
	// LockDir holds the per-session lock files.
	LockDir string
	// Login runs an interactive login for a session.
	Login func(ctx context.Context, s *Session) (*securestorage.SSOToken, error)
	// Refresh exchanges the refresh token of t for a new token.
	Refresh func(ctx context.Context, t securestorage.SSOToken) (*securestorage.SSOToken, error)
	Now     func() time.Time
}

// NewTokenManager returns a TokenManager backed by the keychain, with locks
// under ~/.aws-fuzzy/locks. printOnly makes logins print the URL instead of
// opening a browser.
func NewTokenManager(printOnly bool) (*TokenManager, error) {
	dir, err := afconfig.ConfigFolder()
	if err != nil {
		return nil, err
	}
	return &TokenManager{
		Store:   securestorage.NewSecureSSOTokenStorage(),
		LockDir: filepath.Join(dir, "locks"),
		Login: func(ctx context.Context, s *Session) (*securestorage.SSOToken, error) {
			return SSOLoginFlow(ctx, s, printOnly)
		},
		Refresh: RefreshSSOToken,
		Now:     time.Now,
	}, nil
}

var unsafeFileChars = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// LockPath returns the lock file of a session. The hash keeps two names that
// sanitise to the same string apart.
func (m *TokenManager) LockPath(session string) string {
	sum := sha256.Sum256([]byte(session))
	return filepath.Join(m.LockDir, "sso-"+unsafeFileChars.ReplaceAllString(session, "_")+"-"+hex.EncodeToString(sum[:4])+".lock")
}

type tokenState int

const (
	tokenMissing tokenState = iota
	tokenExpired
	tokenStale // valid, but within tokenRefreshBuffer of expiry
	tokenFresh
)

func (m *TokenManager) state(t *securestorage.SSOToken) tokenState {
	now := m.Now()
	switch {
	case t == nil:
		return tokenMissing
	case t.Expiry.Before(now):
		return tokenExpired
	case t.Expiry.Before(now.Add(tokenRefreshBuffer)):
		return tokenStale
	default:
		return tokenFresh
	}
}

func (m *TokenManager) load(session string) *securestorage.SSOToken {
	t, err := m.Store.Get(session)
	if err != nil {
		if !errors.Is(err, securestorage.ErrNotFound) {
			clio.Warnf("error retrieving IAM Identity Center token from secure storage: %s", err.Error())
		}
		return nil
	}
	return t
}

// Cached returns the stored token of a session without refreshing it or
// logging in. It is nil when no token is stored.
func (m *TokenManager) Cached(session string) *securestorage.SSOToken {
	return m.load(session)
}

// Token returns a valid access token for the session.
func (m *TokenManager) Token(ctx context.Context, s *Session) (*securestorage.SSOToken, error) {
	if t := m.load(s.Name); m.state(t) == tokenFresh {
		return t, nil
	}

	lockCtx, cancel := context.WithTimeout(ctx, lockTimeout)
	defer cancel()
	unlock, err := filelock.Lock(lockCtx, m.LockPath(s.Name), func() {
		clio.Infof("Waiting for another aws-fuzzy process to finish logging in to sso-session %s...", s.Name)
	})
	if err != nil {
		return nil, fmt.Errorf("locking sso-session %s: %w", s.Name, err)
	}
	defer func() { _ = unlock() }()

	// another process may have refreshed or logged in while this one waited
	t := m.load(s.Name)
	st := m.state(t)
	if st == tokenFresh {
		return t, nil
	}

	if st == tokenStale || st == tokenExpired {
		if nt, ok := m.tryRefresh(ctx, s.Name, *t); ok {
			return nt, nil
		}
		if st == tokenStale {
			// cannot refresh now, but the token still works
			return t, nil
		}
	}

	nt, err := m.Login(ctx, s)
	if err != nil {
		return nil, err
	}
	if err := m.Store.Store(s.Name, *nt); err != nil {
		clio.Debugf("writing sso token to secure storage: %s", err.Error())
	}
	return nt, nil
}

// tryRefresh refreshes t when it carries a refresh token and its client
// registration is still valid, and stores the result.
func (m *TokenManager) tryRefresh(ctx context.Context, session string, t securestorage.SSOToken) (*securestorage.SSOToken, bool) {
	if !t.HasRefreshToken() {
		return nil, false
	}
	if !t.RegistrationExpiresAt.IsZero() && t.RegistrationExpiresAt.Before(m.Now()) {
		clio.Warnf("SSO client registration has expired (after ~90 days). A full re-registration and device authorization will be required.")
		return nil, false
	}
	if t.Region == "" {
		clio.Errorf("existing token had no SSO region set")
		return nil, false
	}
	nt, err := m.Refresh(ctx, t)
	if err != nil {
		var invalidGrant *ssooidctypes.InvalidGrantException
		if errors.As(err, &invalidGrant) {
			clio.Warnf("Your IAM Identity Center portal session has expired. Re-authentication required.")
			clio.Warnf("To reduce login frequency, ask your AWS admin to increase the portal session duration in IAM Identity Center > Settings > Authentication (max 90 days).")
		} else {
			clio.Errorf("error refreshing AWS IAM Identity Center token: %s", err.Error())
		}
		return nil, false
	}
	clio.Debugf("successfully refreshed IAM Identity Center access token")
	if err := m.Store.Store(session, *nt); err != nil {
		clio.Debugf("writing sso token to secure storage: %s", err.Error())
	}
	return nt, true
}

// Invalidate drops the stored token of a session, for example after AWS
// rejected it.
func (m *TokenManager) Invalidate(session string) {
	if err := m.Store.Clear(session); err != nil {
		clio.Debugf("clearing sso token from secure storage: %s", err.Error())
	}
}

// RefreshSSOToken exchanges the refresh token of t for a new access token.
func RefreshSSOToken(ctx context.Context, t securestorage.SSOToken) (*securestorage.SSOToken, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading default AWS config for token refresh: %w", err)
	}
	cfg.Region = t.Region
	client := ssooidc.NewFromConfig(cfg)
	res, err := client.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     &t.ClientID,
		ClientSecret: &t.ClientSecret,
		GrantType:    aws.String(GrantTypeRefreshToken),
		RefreshToken: t.RefreshToken,
		Scope:        []string{securestorage.ScopeAccountAccess},
	})
	if err != nil {
		return nil, err
	}
	return &securestorage.SSOToken{
		AccessToken:           aws.ToString(res.AccessToken),
		Expiry:                time.Now().Add(time.Duration(res.ExpiresIn) * time.Second),
		ClientID:              t.ClientID,
		ClientSecret:          t.ClientSecret,
		RegistrationExpiresAt: t.RegistrationExpiresAt,
		RefreshToken:          res.RefreshToken,
		Region:                t.Region,
	}, nil
}
