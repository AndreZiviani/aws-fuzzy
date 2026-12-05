package sso

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	"github.com/AndreZiviani/aws-fuzzy/internal/securestorage"
)

// Status prints, for each sso-session, until when its stored token is valid
// and whether a refresh token is held. It reads the keychain only: it never
// refreshes a token nor logs in.
type Status struct{}

// tokenReader is the part of TokenManager that status needs.
type tokenReader interface {
	Cached(session string) *securestorage.SSOToken
}

// writeStatus prints one row per session of cfg.
func writeStatus(w io.Writer, cfg *awsprofile.Config, tokens tokenReader, now time.Time) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SESSION\tTOKEN\tEXPIRES\tREFRESH TOKEN")
	for _, name := range cfg.SessionNames {
		t := tokens.Cached(name)
		state, expires, refresh := "none", "-", "no"
		if t != nil {
			expires = t.Expiry.Local().Format(time.RFC3339)
			state = "valid"
			if !t.Expiry.After(now) {
				state = "expired"
			}
			if t.HasRefreshToken() {
				refresh = "yes"
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, state, expires, refresh)
	}
	return tw.Flush()
}

func (s *Status) Execute() error {
	cfg, err := awsprofile.Load()
	if err != nil {
		return err
	}
	tokens, err := awsprofile.NewTokenManager(false)
	if err != nil {
		return err
	}
	return writeStatus(os.Stdout, cfg, tokens, time.Now())
}

// SessionLogin logs sso-sessions in up front, so later commands find a
// valid token. Each session goes through the same lock as any other login.
type SessionLogin struct {
	Session string
	All     bool
	Url     bool
}

// tokenGetter is the part of TokenManager that SessionLogin needs.
type tokenGetter interface {
	Token(ctx context.Context, s *awsprofile.Session) (*securestorage.SSOToken, error)
}

// loginSessions gets a valid token for each named session, logging in or
// refreshing as needed, and reports each result on w.
func loginSessions(ctx context.Context, w io.Writer, cfg *awsprofile.Config, tokens tokenGetter, names []string) error {
	var errs []error
	for _, name := range names {
		s, err := cfg.Session(name)
		if err == nil {
			var t *securestorage.SSOToken
			t, err = tokens.Token(ctx, s)
			if err == nil {
				fmt.Fprintf(w, "sso-session %s: logged in, token valid until %s\n", name, t.Expiry.Local().Format(time.RFC3339))
				continue
			}
		}
		fmt.Fprintf(w, "sso-session %s: %s\n", name, err)
		errs = append(errs, fmt.Errorf("sso-session %s: %w", name, err))
	}
	return errors.Join(errs...)
}

func (l *SessionLogin) Execute(ctx context.Context) error {
	if l.All == (l.Session != "") {
		return errors.New("give either --session NAME or --all")
	}
	cfg, err := awsprofile.Load()
	if err != nil {
		return err
	}
	names := []string{l.Session}
	if l.All {
		names = cfg.SessionNames
		if len(names) == 0 {
			return errors.New("no [sso-session] sections found in " + awsprofile.ConfigFilePath())
		}
	}
	tokens, err := awsprofile.NewTokenManager(l.Url)
	if err != nil {
		return err
	}
	return loginSessions(ctx, os.Stderr, cfg, tokens, names)
}
