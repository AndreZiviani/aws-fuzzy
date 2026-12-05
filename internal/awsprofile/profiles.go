package awsprofile

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/common-fate/clio"
	"gopkg.in/ini.v1"
)

// Kind tells how the credentials of a profile are obtained.
type Kind int

const (
	// KindSDK profiles are resolved by the AWS SDK shared config chain:
	// static keys, role_arn/source_profile chains, foreign credential_process.
	KindSDK Kind = iota
	// KindSSO profiles name an IAM Identity Center (session, account, role)
	// triple, resolved in-process with the token cached in the keychain.
	KindSSO
	// KindAlias profiles run `aws-fuzzy sso credential-process --profile X`
	// for another profile X.
	KindAlias
	// KindInvalid profiles cannot be resolved; Err says why.
	KindInvalid
)

// SSOTarget identifies a role in IAM Identity Center.
type SSOTarget struct {
	Session string
	Account string
	Role    string
}

// Complete reports whether all three fields are set.
func (t SSOTarget) Complete() bool {
	return t.Session != "" && t.Account != "" && t.Role != ""
}

// Profile is a named profile from the AWS config or credentials file.
type Profile struct {
	Name    string
	File    string
	Section *ini.Section

	Kind Kind
	// SSO is set for KindSSO profiles.
	SSO SSOTarget
	// AliasOf is set for KindAlias profiles.
	AliasOf string
	// Err is set for KindInvalid profiles.
	Err error
}

// Session is an [sso-session NAME] section.
type Session struct {
	Name     string
	StartURL string
	Region   string
	Section  *ini.Section
}

// Config holds the profiles and sso-sessions of the AWS config and
// credentials files.
type Config struct {
	// ProfileNames and SessionNames are sorted.
	ProfileNames []string
	SessionNames []string
	profiles     map[string]*Profile
	sessions     map[string]*Session
}

var (
	ErrProfileNotFound = errors.New("profile not found")
	ErrSessionNotFound = errors.New("sso-session not found")
)

// ErrOldFormat is returned for profiles still using the aws_fuzzy_sso_* keys.
var ErrOldFormat = errors.New("uses the old aws-fuzzy profile format, run `aws-fuzzy sso migrate`")

// ConfigFilePath returns the AWS config file path, honouring AWS_CONFIG_FILE.
func ConfigFilePath() string {
	if p := os.Getenv("AWS_CONFIG_FILE"); p != "" {
		return p
	}
	return config.DefaultSharedConfigFilename()
}

// CredentialsFilePath returns the AWS credentials file path, honouring
// AWS_SHARED_CREDENTIALS_FILE.
func CredentialsFilePath() string {
	if p := os.Getenv("AWS_SHARED_CREDENTIALS_FILE"); p != "" {
		return p
	}
	return config.DefaultSharedCredentialsFilename()
}

// Load reads the AWS config and credentials files. Missing files are not an
// error. It never contacts AWS nor the keychain.
func Load() (*Config, error) {
	c := &Config{profiles: map[string]*Profile{}, sessions: map[string]*Session{}}
	if err := c.loadConfigFile(ConfigFilePath()); err != nil {
		return nil, err
	}
	if err := c.loadCredentialsFile(CredentialsFilePath()); err != nil {
		return nil, err
	}
	sort.Strings(c.ProfileNames)
	sort.Strings(c.SessionNames)
	return c, nil
}

func loadIni(path string) (*ini.File, error) {
	f, err := ini.LoadSources(ini.LoadOptions{}, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

func (c *Config) loadConfigFile(path string) error {
	f, err := loadIni(path)
	if err != nil || f == nil {
		return err
	}
	for _, section := range f.Sections() {
		name := section.Name()
		switch {
		case name == "default" || (strings.HasPrefix(name, "profile ") && len(name) > len("profile ")):
			pname := strings.TrimSpace(strings.TrimPrefix(name, "profile "))
			if !IsLegalProfileName(pname) {
				continue
			}
			p := &Profile{Name: pname, File: path, Section: section}
			classify(p)
			c.profiles[pname] = p
			c.ProfileNames = append(c.ProfileNames, pname)
		case strings.HasPrefix(name, "sso-session ") && len(name) > len("sso-session "):
			sname := strings.TrimSpace(strings.TrimPrefix(name, "sso-session "))
			if !IsLegalProfileName(sname) {
				continue
			}
			c.sessions[sname] = &Session{
				Name:     sname,
				StartURL: keyValue(section, "sso_start_url"),
				Region:   keyValue(section, "sso_region"),
				Section:  section,
			}
			c.SessionNames = append(c.SessionNames, sname)
		}
	}
	return nil
}

func (c *Config) loadCredentialsFile(path string) error {
	f, err := loadIni(path)
	if err != nil || f == nil {
		return err
	}
	for _, section := range f.Sections() {
		name := section.Name()
		if name == ini.DefaultSection || !IsLegalProfileName(name) {
			continue
		}
		if _, exists := c.profiles[name]; exists {
			// the config file takes precedence
			continue
		}
		p := &Profile{Name: name, File: path, Section: section}
		classify(p)
		c.profiles[name] = p
		c.ProfileNames = append(c.ProfileNames, name)
	}
	return nil
}

var illegalProfileNameCharacters = regexp.MustCompile(`[\\[\];'" ]`)

// IsLegalProfileName returns true if the name contains no character that
// breaks the config file format.
func IsLegalProfileName(name string) bool {
	if illegalProfileNameCharacters.MatchString(name) {
		clio.Warnf("The profile %s cannot be loaded because the name contains one or more of these characters '\\][;'\"'", name)
		return false
	}
	return true
}

// Profile returns a profile by name.
func (c *Config) Profile(name string) (*Profile, error) {
	if p, ok := c.profiles[name]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrProfileNotFound, name)
}

// Session returns an sso-session by name.
func (c *Config) Session(name string) (*Session, error) {
	s, ok := c.sessions[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrSessionNotFound, name)
	}
	if s.StartURL == "" || s.Region == "" {
		return nil, fmt.Errorf("sso-session %s must set sso_start_url and sso_region", name)
	}
	return s, nil
}

// ProfileForAccount returns the first profile, by name, whose AccountID is id.
func (c *Config) ProfileForAccount(id string) (*Profile, error) {
	for _, name := range c.ProfileNames {
		if p := c.profiles[name]; p.AccountID() == id {
			return p, nil
		}
	}
	return nil, fmt.Errorf("could not find a profile with account id %s", id)
}

// CredentialProcess returns the credential_process value, or "".
func (p *Profile) CredentialProcess() string {
	return keyValue(p.Section, "credential_process")
}

// Region returns the region key of the profile, or "".
func (p *Profile) Region() string {
	return keyValue(p.Section, "region")
}

// AccountID returns the account of an SSO profile, else the account of its
// role_arn, else "".
func (p *Profile) AccountID() string {
	if p.Kind == KindSSO {
		return p.SSO.Account
	}
	if roleARN := keyValue(p.Section, "role_arn"); roleARN != "" {
		if a, err := arn.Parse(roleARN); err == nil {
			return a.AccountID
		}
	}
	return ""
}
