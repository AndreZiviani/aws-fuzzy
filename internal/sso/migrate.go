package sso

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
)

// Migrate converts the profiles and sso-sessions of an AWS config file from
// the aws_fuzzy_sso_* keys to the current format. It edits only the lines it
// converts; every other byte of the file is kept.
type Migrate struct {
	File  string
	Write bool
}

var (
	sectionLine = regexp.MustCompile(`^\s*\[\s*([^\]]*?)\s*\]`)
	keyLine     = regexp.MustCompile(`^(\s*)([^=:#;\s][^=:]*?)(\s*[=:]\s*)(.*?)(\s*)$`)
	inlineNote  = regexp.MustCompile(`\s+[#;].*$`)
)

const oldPrefix = "aws_fuzzy_sso_"

// iniLine is one physical line of the file and, for key lines, its parts.
type iniLine struct {
	text   string // the line as read, with its line ending
	key    string
	indent string
	sep    string
	value  string // without any inline comment
	note   string // inline comment, with its leading whitespace
	drop   bool
}

func (l *iniLine) setValue(v string) {
	end := lineEnding(l.text)
	l.text = l.indent + l.key + l.sep + v + l.note + end
	l.value = v
}

func (l *iniLine) rename(key string) {
	end := lineEnding(l.text)
	body := strings.TrimRight(l.text, "\r\n")
	l.text = l.indent + key + strings.TrimPrefix(body, l.indent+l.key) + end
	l.key = key
}

type iniSection struct {
	name  string
	lines []*iniLine // header first, when there is one
}

func (s *iniSection) find(key string) *iniLine {
	for _, l := range s.lines {
		if l.key == key && !l.drop {
			return l
		}
	}
	return nil
}

func parseIni(content string) []*iniSection {
	sections := []*iniSection{{}}
	for _, text := range splitLines(content) {
		body := strings.TrimRight(text, "\r\n")
		l := &iniLine{text: text}
		if m := sectionLine.FindStringSubmatch(body); m != nil {
			sections = append(sections, &iniSection{name: m[1], lines: []*iniLine{l}})
			continue
		}
		if m := keyLine.FindStringSubmatch(body); m != nil {
			l.indent, l.key, l.sep = m[1], m[2], m[3]
			l.note = inlineNote.FindString(m[4])
			l.value = strings.TrimSuffix(m[4], l.note)
		}
		cur := sections[len(sections)-1]
		cur.lines = append(cur.lines, l)
	}
	return sections
}

func renderIni(sections []*iniSection) string {
	var b strings.Builder
	for _, s := range sections {
		for _, l := range s.lines {
			if !l.drop {
				b.WriteString(l.text)
			}
		}
	}
	return b.String()
}

// MigrationResult is the outcome of migrateConfig.
type MigrationResult struct {
	Content  string
	Changes  []string
	Warnings []string
}

type sessionInfo struct{ startURL, region string }

// migrateConfig converts old-format sections in content.
func migrateConfig(content string) MigrationResult {
	var res MigrationResult
	sections := parseIni(content)

	sessions := map[string]sessionInfo{}
	for _, s := range sections {
		name, ok := strings.CutPrefix(s.name, "sso-session ")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		info, changed, warn := migrateSession(s, name)
		sessions[name] = info
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
		if changed {
			res.Changes = append(res.Changes, "sso-session "+name+": renamed aws_fuzzy_sso_start_url/aws_fuzzy_sso_region to sso_start_url/sso_region")
		}
	}

	for _, s := range sections {
		var name string
		switch {
		case s.name == "default":
			name = "default"
		case strings.HasPrefix(s.name, "profile "):
			name = strings.TrimSpace(strings.TrimPrefix(s.name, "profile "))
		default:
			continue
		}
		change, warn := migrateProfile(s, name, sessions)
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
		if change != "" {
			res.Changes = append(res.Changes, change)
		}
	}

	res.Content = renderIni(sections)
	return res
}

func migrateSession(s *iniSection, name string) (sessionInfo, bool, string) {
	changed := false
	for _, pair := range [][2]string{{oldPrefix + "start_url", "sso_start_url"}, {oldPrefix + "region", "sso_region"}} {
		old := s.find(pair[0])
		if old == nil {
			continue
		}
		std := s.find(pair[1])
		switch {
		case std == nil:
			old.rename(pair[1])
			changed = true
		case std.value == old.value:
			old.drop = true
			changed = true
		default:
			return sessionInfo{}, false, fmt.Sprintf("sso-session %s: %s and %s differ, left unchanged", name, pair[0], pair[1])
		}
	}
	info := sessionInfo{}
	if l := s.find("sso_start_url"); l != nil {
		info.startURL = l.value
	}
	if l := s.find("sso_region"); l != nil {
		info.region = l.value
	}
	return info, changed, ""
}

func migrateProfile(s *iniSection, name string, sessions map[string]sessionInfo) (change, warning string) {
	var oldLines []*iniLine
	values := map[string]string{}
	for _, l := range s.lines {
		if strings.HasPrefix(l.key, oldPrefix) {
			oldLines = append(oldLines, l)
			values[strings.TrimPrefix(l.key, oldPrefix)] = l.value
		}
	}
	cp := s.find("credential_process")

	if len(oldLines) == 0 {
		if cp != nil {
			if args, ok := awsprofile.ParseCredentialProcess(cp.value); ok && !args.SSO.Complete() && (args.Profile == "" || args.Profile == name) {
				return "", fmt.Sprintf("profile %s: runs aws-fuzzy credential-process for itself but has no aws_fuzzy_sso_* keys, left unchanged", name)
			}
		}
		return "", ""
	}

	target := awsprofile.SSOTarget{Session: values["session"], Account: values["account_id"], Role: values["role_name"]}
	if target.Account == "" || target.Role == "" {
		return "", fmt.Sprintf("profile %s: needs aws_fuzzy_sso_account_id and aws_fuzzy_sso_role_name, left unchanged", name)
	}
	if target.Session == "" {
		// per-profile start URL form: reuse the one session with the same portal
		var matches []string
		for sname, info := range sessions {
			if info.startURL == values["start_url"] && info.region == values["region"] {
				matches = append(matches, sname)
			}
		}
		if len(matches) != 1 {
			return "", fmt.Sprintf("profile %s: sets its own start URL; add one [sso-session] with sso_start_url = %s and sso_region = %s, then run migrate again", name, values["start_url"], values["region"])
		}
		target.Session = matches[0]
	} else if _, ok := sessions[target.Session]; !ok {
		warning = fmt.Sprintf("profile %s: sso-session %s is not defined in this file", name, target.Session)
	}

	executable := "aws-fuzzy"
	if cp != nil {
		args, ok := awsprofile.ParseCredentialProcess(cp.value)
		if !ok {
			return "", fmt.Sprintf("profile %s: has aws_fuzzy_sso_* keys but its credential_process is not aws-fuzzy, left unchanged", name)
		}
		executable = args.Executable
	}
	line := awsprofile.FormatCredentialProcess(executable, target)

	if cp != nil {
		cp.setValue(line)
	} else {
		// put the new line where the first old key was
		first := oldLines[0]
		first.drop = false
		first.key, first.sep, first.note = "credential_process", " = ", ""
		first.setValue(line)
		oldLines = oldLines[1:]
	}
	for _, l := range oldLines {
		l.drop = true
	}
	return fmt.Sprintf("profile %s: credential_process --session %s --account %s --role %s", name, target.Session, target.Account, target.Role), warning
}

func (m *Migrate) Execute(ctx context.Context) error {
	path := m.File
	if path == "" {
		path = awsprofile.ConfigFilePath()
	}
	orig, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s does not exist", path)
		}
		return err
	}

	res := migrateConfig(string(orig))
	sort.Strings(res.Warnings)
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	if res.Content == string(orig) {
		fmt.Fprintf(os.Stderr, "%s: nothing to migrate\n", path)
		return nil
	}
	for _, c := range res.Changes {
		fmt.Fprintln(os.Stderr, c)
	}

	if !m.Write {
		fmt.Print(unifiedDiff(path, string(orig), res.Content))
		fmt.Fprintln(os.Stderr, "\nNothing written. Run again with --write to apply.")
		return nil
	}
	backup, err := writeWithBackup(path, []byte(res.Content))
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Wrote %s (backup: %s)\n", path, backup)
	return nil
}
