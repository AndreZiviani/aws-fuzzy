package awsprofile

import (
	"fmt"
	"strings"

	"gopkg.in/ini.v1"
)

// keyValue returns the value of key in section, or "" when it is missing.
// Unlike ini.Section.Key, it does not add the key to the section.
func keyValue(s *ini.Section, key string) string {
	if s == nil || !s.HasKey(key) {
		return ""
	}
	return strings.TrimSpace(s.Key(key).String())
}

// CredentialProcessArgs is what ParseCredentialProcess finds in a
// credential_process line that runs `aws-fuzzy sso credential-process`.
type CredentialProcessArgs struct {
	// Executable is the first word of the line as written, for example
	// "aws-fuzzy" or "/usr/local/bin/aws-fuzzy".
	Executable string
	SSO        SSOTarget
	Profile    string
}

// ParseCredentialProcess parses a credential_process value. ok is false when
// the line does not run `aws-fuzzy sso credential-process`.
func ParseCredentialProcess(line string) (args CredentialProcessArgs, ok bool) {
	words := splitWords(line)
	if len(words) < 3 || !isAwsFuzzyExecutable(words[0]) || words[1] != "sso" || words[2] != "credential-process" {
		return CredentialProcessArgs{}, false
	}
	args.Executable = words[0]
	for i := 3; i < len(words); i++ {
		name, value, hasValue := strings.Cut(words[i], "=")
		if !hasValue {
			if i+1 >= len(words) {
				break
			}
			value = words[i+1]
		}
		var dst *string
		switch name {
		case "--session":
			dst = &args.SSO.Session
		case "--account":
			dst = &args.SSO.Account
		case "--role":
			dst = &args.SSO.Role
		case "--profile", "-p":
			dst = &args.Profile
		default:
			continue
		}
		*dst = value
		if !hasValue {
			i++
		}
	}
	return args, true
}

// FormatCredentialProcess builds the credential_process value for an SSO
// target. Values are quoted only when they contain whitespace or quotes.
func FormatCredentialProcess(executable string, t SSOTarget) string {
	if executable == "" {
		executable = "aws-fuzzy"
	}
	return fmt.Sprintf("%s sso credential-process --session %s --account %s --role %s",
		quoteWord(executable), quoteWord(t.Session), quoteWord(t.Account), quoteWord(t.Role))
}

func quoteWord(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'") {
		return s
	}
	if !strings.Contains(s, `"`) {
		return `"` + s + `"`
	}
	return "'" + s + "'"
}

func isAwsFuzzyExecutable(word string) bool {
	// split on both separators: filepath.Base ignores backslashes outside windows
	base := word
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	base = strings.TrimSuffix(strings.ToLower(base), ".exe")
	return base == "aws-fuzzy" || base == "aws_fuzzy"
}

// splitWords splits a command line on whitespace, honouring single and
// double quotes. Backslashes are kept literally, so windows paths survive.
func splitWords(s string) []string {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words
}

// HasOldFormatKeys reports whether a section still has aws_fuzzy_sso_* keys.
func HasOldFormatKeys(s *ini.Section) bool {
	for _, k := range s.KeyStrings() {
		if strings.HasPrefix(k, "aws_fuzzy_sso_") {
			return true
		}
	}
	return false
}

// classify sets Kind and the matching fields of a profile from its keys.
func classify(p *Profile) {
	s := p.Section
	if line := keyValue(s, "credential_process"); line != "" {
		if args, ok := ParseCredentialProcess(line); ok {
			switch {
			case args.SSO.Complete():
				p.Kind, p.SSO = KindSSO, args.SSO
			case args.SSO != (SSOTarget{}):
				p.Kind = KindInvalid
				p.Err = fmt.Errorf("profile %s: credential_process needs --session, --account and --role", p.Name)
			case HasOldFormatKeys(s) || args.Profile == "" || args.Profile == p.Name:
				p.Kind = KindInvalid
				p.Err = fmt.Errorf("profile %s %w", p.Name, errOldFormat)
			default:
				p.Kind, p.AliasOf = KindAlias, args.Profile
			}
			return
		}
	}
	if HasOldFormatKeys(s) {
		p.Kind = KindInvalid
		p.Err = fmt.Errorf("profile %s %w", p.Name, errOldFormat)
		return
	}
	native := SSOTarget{
		Session: keyValue(s, "sso_session"),
		Account: keyValue(s, "sso_account_id"),
		Role:    keyValue(s, "sso_role_name"),
	}
	if native.Complete() {
		p.Kind, p.SSO = KindSSO, native
		return
	}
	p.Kind = KindSDK
}
