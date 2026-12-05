package awsprofile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AndreZiviani/aws-fuzzy/internal/keyring"
)

// testEnv points HOME, the AWS config files and the keyring at temporary
// stand-ins, so no test reads or writes the real ones.
func testEnv(t *testing.T, configFile, credentialsFile string) string {
	t.Helper()
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	for _, k := range []string{"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_REGION", "AWS_DEFAULT_REGION", "AWS_FUZZY_USE_DEVICE_CODE"} {
		t.Setenv(k, "")
	}
	cfgPath := filepath.Join(dir, "config")
	credPath := filepath.Join(dir, "credentials")
	if err := os.WriteFile(cfgPath, []byte(configFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credPath, []byte(credentialsFile), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", cfgPath)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credPath)
	return dir
}

// mixedConfig has every profile shape aws-fuzzy has to tell apart.
const mixedConfig = `# personal identity
[sso-session corp]
sso_start_url = https://example-corp.awsapps.com/start
sso_region    = sa-east-1
aws_fuzzy_firefox_color = blue

[sso-session corp-admin]
sso_start_url = https://example-corp.awsapps.com/start
sso_region    = sa-east-1

[profile dev]
region = us-east-1
credential_process = aws-fuzzy sso credential-process --session corp --account 111111111111 --role admin

[profile quoted]
credential_process = "/opt/my tools/aws-fuzzy" sso credential-process --session=corp --account=222222222222 --role "Read Only"

[profile native]
sso_session    = corp-admin
sso_account_id = 333333333333
sso_role_name  = poweruser

[profile chain]
role_arn       = arn:aws:iam::444444444444:role/deploy
source_profile = iam-user
mfa_serial     = arn:aws:iam::555555555555:mfa/someone

[profile foreign]
credential_process = /usr/local/bin/other-tool creds --name x

[profile wrapper]
credential_process = aws-fuzzy sso credential-process --profile chain

[profile old]
aws_fuzzy_sso_session    = corp
aws_fuzzy_sso_account_id = 666666666666
aws_fuzzy_sso_role_name  = admin
credential_process = aws-fuzzy sso credential-process --profile old

[profile partial]
credential_process = aws-fuzzy sso credential-process --session corp --account 777777777777
`

const mixedCredentials = `[iam-user]
aws_access_key_id     = AKIAEXAMPLEEXAMPLE01
aws_secret_access_key = secretsecretsecretsecretsecretsecret0001

[static]
aws_access_key_id     = AKIAEXAMPLEEXAMPLE02
aws_secret_access_key = secretsecretsecretsecretsecretsecret0002
`
