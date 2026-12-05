package sso

import (
	"bufio"
	"io"
	"os"
	"strings"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
)

// Profiles lists the profiles of the AWS config and credentials files. It
// reads only those files: no AWS call, no keychain, no login.
type Profiles struct {
	Session string
}

// writeProfiles prints one line per profile, sorted by name, with the
// tab-separated columns name, account, role and session.
func writeProfiles(w io.Writer, cfg *awsprofile.Config, session string) error {
	bw := bufio.NewWriter(w)
	for _, name := range cfg.ProfileNames {
		p, err := cfg.Profile(name)
		if err != nil {
			return err
		}
		var t awsprofile.SSOTarget
		if p.Kind == awsprofile.KindSSO {
			t = p.SSO
		}
		if session != "" && t.Session != session {
			continue
		}
		if _, err := bw.WriteString(strings.Join([]string{name, p.AccountID(), t.Role, t.Session}, "\t") + "\n"); err != nil {
			return err
		}
	}
	return bw.Flush()
}

func (p *Profiles) Execute() error {
	cfg, err := awsprofile.Load()
	if err != nil {
		return err
	}
	return writeProfiles(os.Stdout, cfg, p.Session)
}
