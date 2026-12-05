package sso

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
)

const oldConfig = `# AWS config, managed by hand
[default]
region = us-east-1
output = json

; corporate portal
[sso-session corp]
aws_fuzzy_sso_start_url = https://example-corp.awsapps.com/start
aws_fuzzy_sso_region    = sa-east-1
aws_fuzzy_firefox_color = blue

[sso-session native-sess]
sso_start_url = https://example-other.awsapps.com/start
sso_region = us-east-1

[profile dev]
region = us-east-1
aws_fuzzy_sso_session    = corp
aws_fuzzy_sso_account_id = 111111111111
aws_fuzzy_sso_role_name  = admin
credential_process = /usr/local/bin/aws-fuzzy sso credential-process --profile dev   # keep me

# the role chain below must not change
[profile chain]
role_arn       = arn:aws:iam::444444444444:role/deploy
source_profile = iam-user
mfa_serial     = arn:aws:iam::555555555555:mfa/someone
s3 =
    max_concurrent_requests = 20

[profile native]
sso_session    = native-sess
sso_account_id = 333333333333
sso_role_name  = poweruser

[profile no-cp]
aws_fuzzy_sso_session    = corp
aws_fuzzy_sso_account_id = 222222222222
aws_fuzzy_sso_role_name  = Read Only
region = eu-west-1

[profile legacy]
aws_fuzzy_sso_start_url  = https://example-corp.awsapps.com/start
aws_fuzzy_sso_region     = sa-east-1
aws_fuzzy_sso_account_id = 666666666666
aws_fuzzy_sso_role_name  = admin
credential_process = aws-fuzzy sso credential-process --profile legacy

[profile orphan]
aws_fuzzy_sso_start_url  = https://unknown.awsapps.com/start
aws_fuzzy_sso_region     = us-east-1
aws_fuzzy_sso_account_id = 777777777777
aws_fuzzy_sso_role_name  = admin
credential_process = aws-fuzzy sso credential-process --profile orphan
`

const wantMigrated = `# AWS config, managed by hand
[default]
region = us-east-1
output = json

; corporate portal
[sso-session corp]
sso_start_url = https://example-corp.awsapps.com/start
sso_region    = sa-east-1
aws_fuzzy_firefox_color = blue

[sso-session native-sess]
sso_start_url = https://example-other.awsapps.com/start
sso_region = us-east-1

[profile dev]
region = us-east-1
credential_process = /usr/local/bin/aws-fuzzy sso credential-process --session corp --account 111111111111 --role admin   # keep me

# the role chain below must not change
[profile chain]
role_arn       = arn:aws:iam::444444444444:role/deploy
source_profile = iam-user
mfa_serial     = arn:aws:iam::555555555555:mfa/someone
s3 =
    max_concurrent_requests = 20

[profile native]
sso_session    = native-sess
sso_account_id = 333333333333
sso_role_name  = poweruser

[profile no-cp]
credential_process = aws-fuzzy sso credential-process --session corp --account 222222222222 --role "Read Only"
region = eu-west-1

[profile legacy]
credential_process = aws-fuzzy sso credential-process --session corp --account 666666666666 --role admin

[profile orphan]
aws_fuzzy_sso_start_url  = https://unknown.awsapps.com/start
aws_fuzzy_sso_region     = us-east-1
aws_fuzzy_sso_account_id = 777777777777
aws_fuzzy_sso_role_name  = admin
credential_process = aws-fuzzy sso credential-process --profile orphan
`

func TestMigrateConfig(t *testing.T) {
	res := migrateConfig(oldConfig)
	if res.Content != wantMigrated {
		t.Fatalf("migrated config differs:\n%s", unifiedDiff("config", wantMigrated, res.Content))
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "profile orphan") {
		t.Errorf("warnings = %q, want one about the orphan profile", res.Warnings)
	}
	if len(res.Changes) != 4 {
		t.Errorf("changes = %q, want the corp session and three profiles", res.Changes)
	}

	// a second run is a no-op
	again := migrateConfig(res.Content)
	if again.Content != res.Content || len(again.Changes) != 0 {
		t.Errorf("migration is not idempotent: %q", again.Changes)
	}
}

// Every line the migration does not convert must come out byte for byte,
// whatever its line endings and trailing whitespace.
func TestMigratePreservesUnrelatedBytes(t *testing.T) {
	in := strings.ReplaceAll(oldConfig, "\n", "\r\n")
	in = strings.Replace(in, "output = json", "output = json \t", 1)
	in = strings.TrimSuffix(in, "\r\n") // no final newline

	res := migrateConfig(in)
	out := res.Content

	inLines, outLines := splitLines(in), splitLines(out)
	converted := func(line string) bool {
		return strings.Contains(line, "aws_fuzzy_sso_") || strings.HasPrefix(line, "credential_process")
	}
	j := 0
	for _, l := range inLines {
		if converted(l) {
			continue
		}
		for j < len(outLines) && outLines[j] != l {
			if !strings.HasPrefix(outLines[j], "credential_process") && !strings.HasPrefix(outLines[j], "sso_") {
				t.Fatalf("unexpected output line %q while looking for %q", outLines[j], l)
			}
			j++
		}
		if j == len(outLines) {
			t.Fatalf("input line %q is missing from the output", l)
		}
		j++
	}
	for _, l := range outLines {
		if lineEnding(l) == "\n" {
			t.Errorf("line %q lost its CRLF ending", l)
		}
	}
	if strings.HasSuffix(out, "\n") {
		t.Error("a final newline was added")
	}
}

func TestMigratedConfigClassifies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(migrateConfig(oldConfig).Content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "none"))
	cfg, err := awsprofile.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]awsprofile.SSOTarget{
		"dev":    {Session: "corp", Account: "111111111111", Role: "admin"},
		"no-cp":  {Session: "corp", Account: "222222222222", Role: "Read Only"},
		"legacy": {Session: "corp", Account: "666666666666", Role: "admin"},
		"native": {Session: "native-sess", Account: "333333333333", Role: "poweruser"},
	}
	for name, target := range want {
		p, err := cfg.Profile(name)
		if err != nil || p.Kind != awsprofile.KindSSO || p.SSO != target {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	if s, err := cfg.Session("corp"); err != nil || s.Region != "sa-east-1" {
		t.Errorf("session corp: %+v, %v", s, err)
	}
}

func TestMigrateWriteKeepsBackupAndSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles-config")
	if err := os.WriteFile(real, []byte(oldConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "config")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	if err := (&Migrate{File: link}).Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(real); string(b) != oldConfig {
		t.Fatal("dry run modified the file")
	}

	if err := (&Migrate{File: link, Write: true}).Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced by a file")
	}
	b, _ := os.ReadFile(real)
	if string(b) != wantMigrated {
		t.Fatal("the link target was not migrated")
	}
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
	backups, _ := filepath.Glob(real + ".bak-*")
	if len(backups) != 1 {
		t.Fatalf("backups = %v", backups)
	}
	if b, _ := os.ReadFile(backups[0]); string(b) != oldConfig {
		t.Error("the backup does not hold the original file")
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".*aws-fuzzy*"))
	if len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}
}

func TestUnifiedDiff(t *testing.T) {
	a := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nl\n"
	b := "a\nb\nc\nD\ne\nf\ng\nh\ni\nj\nl\nk\n"
	got := unifiedDiff("x", a, b)
	want := `--- x
+++ x
@@ -1,7 +1,7 @@
 a
 b
 c
-d
+D
 e
 f
 g
@@ -9,3 +9,4 @@
 i
 j
 l
+k
`
	if got != want {
		t.Errorf("diff:\n%s\nwant:\n%s", got, want)
	}
	if unifiedDiff("x", a, a) != "" {
		t.Error("diff of equal texts is not empty")
	}
}
