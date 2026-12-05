package sso

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
)

const syncConfig = `[sso-session corp]
sso_start_url = https://example-corp.awsapps.com/start
sso_region    = sa-east-1

[sso-session other]
sso_start_url = https://example-other.awsapps.com/start
sso_region    = us-east-1

[profile prod-admin]
credential_process = /opt/bin/aws-fuzzy sso credential-process --session corp --account 111111111111 --role Admin

[profile native]
sso_session    = corp
sso_account_id = 222222222222
sso_role_name  = ReadOnly

[profile gone]
credential_process = aws-fuzzy sso credential-process --session corp --account 999999999999 --role Admin

[profile other-kept]
credential_process = aws-fuzzy sso credential-process --session other --account 333333333333 --role Admin

[profile chain]
role_arn = arn:aws:iam::111111111111:role/deploy
source_profile = prod-admin

[profile dev-readonly]
region = us-east-1
`

func loadTestConfig(t *testing.T, content string) (*awsprofile.Config, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	cfg, err := awsprofile.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg, path
}

func TestPlanSync(t *testing.T) {
	cfg, _ := loadTestConfig(t, syncConfig)
	discovered := map[string][]AccountRole{
		"corp": {
			{AccountID: "111111111111", AccountName: "Prod", Role: "Admin"},     // covered by prod-admin
			{AccountID: "111111111111", AccountName: "Prod", Role: "ReadOnly"},  // new
			{AccountID: "222222222222", AccountName: "Dev", Role: "ReadOnly"},   // covered by native
			{AccountID: "222222222222", AccountName: "Dev", Role: "Admin"},      // new
			{AccountID: "444444444444", AccountName: "Dev", Role: "ReadOnly"},   // new, same name as the next
			{AccountID: "555555555555", AccountName: "My Team!", Role: "Power"}, // new, needs sanitising
		},
		// "other" was not synced: other-kept must not be reported as stale
	}

	plan := planSync(cfg, discovered, "")

	wantAdd := []NewProfile{
		{Name: "dev-admin", AccountName: "Dev", Target: awsprofile.SSOTarget{Session: "corp", Account: "222222222222", Role: "Admin"}},
		{Name: "dev-readonly-2", AccountName: "Dev", Target: awsprofile.SSOTarget{Session: "corp", Account: "444444444444", Role: "ReadOnly"}},
		{Name: "my-team-power", AccountName: "My Team!", Target: awsprofile.SSOTarget{Session: "corp", Account: "555555555555", Role: "Power"}},
		{Name: "prod-readonly", AccountName: "Prod", Target: awsprofile.SSOTarget{Session: "corp", Account: "111111111111", Role: "ReadOnly"}},
	}
	if !reflect.DeepEqual(plan.Add, wantAdd) {
		t.Errorf("Add =\n%+v\nwant\n%+v", plan.Add, wantAdd)
	}
	wantStale := []StaleProfile{{Name: "gone", Target: awsprofile.SSOTarget{Session: "corp", Account: "999999999999", Role: "Admin"}}}
	if !reflect.DeepEqual(plan.Stale, wantStale) {
		t.Errorf("Stale = %+v, want %+v", plan.Stale, wantStale)
	}

	// a custom template with a duplicate across sessions
	plan = planSync(cfg, map[string][]AccountRole{
		"corp":  {{AccountID: "666666666666", AccountName: "Shared", Role: "Admin"}},
		"other": {{AccountID: "666666666666", AccountName: "Shared", Role: "Admin"}, {AccountID: "333333333333", AccountName: "X", Role: "Admin"}},
	}, "{session}_{account_id}")
	var names []string
	for _, p := range plan.Add {
		names = append(names, p.Name)
	}
	if !reflect.DeepEqual(names, []string{"corp_666666666666", "other_666666666666"}) {
		t.Errorf("names = %v", names)
	}
}

func TestRenderAdditionsKeepsExistingBytes(t *testing.T) {
	cfg, _ := loadTestConfig(t, syncConfig)
	plan := planSync(cfg, map[string][]AccountRole{
		"corp": {{AccountID: "111111111111", AccountName: "Prod", Role: "ReadOnly"}},
	}, "")
	out := renderAdditions(syncConfig, plan, executableFor(cfg))
	if !strings.HasPrefix(out, syncConfig) {
		t.Fatal("existing content was changed")
	}
	added := strings.TrimPrefix(out, syncConfig)
	want := "\n[profile prod-readonly]\ncredential_process = aws-fuzzy sso credential-process --session corp --account 111111111111 --role ReadOnly\n"
	if added != want {
		t.Errorf("added %q, want %q", added, want)
	}

	// no final newline in the original file
	trimmed := strings.TrimSuffix(syncConfig, "\n")
	out = renderAdditions(trimmed, plan, "aws-fuzzy")
	if !strings.HasPrefix(out, trimmed+"\n\n[profile prod-readonly]\n") {
		t.Errorf("unexpected join: %q", out[len(trimmed)-10:])
	}

	// the result loads with the new profile classified as its triple
	cfg2, _ := loadTestConfig(t, out)
	p, err := cfg2.Profile("prod-readonly")
	if err != nil || p.SSO != plan.Add[0].Target {
		t.Errorf("new profile = %+v, %v", p, err)
	}
}

func TestExecutableFor(t *testing.T) {
	cfg, _ := loadTestConfig(t, syncConfig)
	if got := executableFor(cfg); got != "aws-fuzzy" {
		t.Errorf("got %q, want the executable most profiles use", got)
	}
	cfg, _ = loadTestConfig(t, "[profile a]\ncredential_process = /opt/bin/aws-fuzzy sso credential-process --session s --account 1 --role r\n")
	if got := executableFor(cfg); got != "/opt/bin/aws-fuzzy" {
		t.Errorf("got %q", got)
	}
	cfg, _ = loadTestConfig(t, "")
	if got := executableFor(cfg); got != "aws-fuzzy" {
		t.Errorf("got %q", got)
	}
}

func TestProfileName(t *testing.T) {
	ar := AccountRole{AccountID: "111111111111", AccountName: "  Data Lake (PROD) ", Role: "AWSAdministratorAccess"}
	if got := profileName(DefaultNameTemplate, "corp", ar); got != "data-lake-prod-awsadministratoraccess" {
		t.Errorf("got %q", got)
	}
	if got := profileName("{session}.{account_id}.{role}", "corp", ar); got != "corp.111111111111.awsadministratoraccess" {
		t.Errorf("got %q", got)
	}
}
