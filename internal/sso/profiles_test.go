package sso

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
)

func TestWriteProfiles(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	credPath := filepath.Join(dir, "credentials")
	config := `[sso-session corp]
sso_start_url = https://example-corp.awsapps.com/start
sso_region = sa-east-1

[profile zeta]
credential_process = aws-fuzzy sso credential-process --session corp --account 111111111111 --role admin

[profile native]
sso_session = other
sso_account_id = 222222222222
sso_role_name = ReadOnly

[profile chain]
role_arn = arn:aws:iam::333333333333:role/deploy
source_profile = static

[profile plain]
region = us-east-1
`
	creds := `[static]
aws_access_key_id = AKIAEXAMPLEEXAMPLE01
aws_secret_access_key = secretsecretsecretsecretsecretsecret0001
`
	if err := os.WriteFile(cfgPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credPath, []byte(creds), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", cfgPath)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credPath)
	cfg, err := awsprofile.Load()
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := writeProfiles(&out, cfg, ""); err != nil {
		t.Fatal(err)
	}
	want := "chain\t333333333333\t\t\n" +
		"native\t222222222222\tReadOnly\tother\n" +
		"plain\t\t\t\n" +
		"static\t\t\t\n" +
		"zeta\t111111111111\tadmin\tcorp\n"
	if out.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", out.String(), want)
	}

	out.Reset()
	if err := writeProfiles(&out, cfg, "corp"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "zeta\t111111111111\tadmin\tcorp\n" {
		t.Errorf("--session corp got %q", out.String())
	}
}
