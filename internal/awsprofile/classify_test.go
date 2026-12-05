package awsprofile

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseCredentialProcess(t *testing.T) {
	tests := []struct {
		line string
		ok   bool
		want CredentialProcessArgs
	}{
		{
			line: "aws-fuzzy sso credential-process --session corp --account 111111111111 --role admin",
			ok:   true,
			want: CredentialProcessArgs{Executable: "aws-fuzzy", SSO: SSOTarget{"corp", "111111111111", "admin"}},
		},
		{
			line: "  /usr/local/bin/aws-fuzzy   sso credential-process --role=admin --session=corp --account=111111111111 ",
			ok:   true,
			want: CredentialProcessArgs{Executable: "/usr/local/bin/aws-fuzzy", SSO: SSOTarget{"corp", "111111111111", "admin"}},
		},
		{
			line: `"/opt/my tools/aws-fuzzy" sso credential-process --session corp --account 1 --role "Read Only"`,
			ok:   true,
			want: CredentialProcessArgs{Executable: "/opt/my tools/aws-fuzzy", SSO: SSOTarget{"corp", "1", "Read Only"}},
		},
		{
			line: `C:\tools\aws-fuzzy.exe sso credential-process -p foo`,
			ok:   true,
			want: CredentialProcessArgs{Executable: `C:\tools\aws-fuzzy.exe`, Profile: "foo"},
		},
		{
			line: "aws-fuzzy sso credential-process --profile foo --verbose",
			ok:   true,
			want: CredentialProcessArgs{Executable: "aws-fuzzy", Profile: "foo"},
		},
		{line: "aws-fuzzy sso login --profile foo", ok: false},
		{line: "other-tool sso credential-process --session corp", ok: false},
		{line: "aws-fuzzy-wrapper sso credential-process --session corp", ok: false},
		{line: "", ok: false},
	}
	for _, tt := range tests {
		got, ok := ParseCredentialProcess(tt.line)
		if ok != tt.ok {
			t.Errorf("%q: ok = %v, want %v", tt.line, ok, tt.ok)
			continue
		}
		if ok && !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: got %+v, want %+v", tt.line, got, tt.want)
		}
	}
}

func TestFormatCredentialProcessRoundTrip(t *testing.T) {
	for _, target := range []SSOTarget{
		{"corp", "111111111111", "admin"},
		{"corp", "111111111111", "Read Only"},
	} {
		for _, exe := range []string{"", "aws-fuzzy", "/opt/my tools/aws-fuzzy"} {
			line := FormatCredentialProcess(exe, target)
			got, ok := ParseCredentialProcess(line)
			if !ok || got.SSO != target {
				t.Errorf("%q parsed as %+v, %v", line, got, ok)
			}
		}
	}
	if got := FormatCredentialProcess("", SSOTarget{"s", "1", "r"}); got != "aws-fuzzy sso credential-process --session s --account 1 --role r" {
		t.Errorf("unexpected line %q", got)
	}
}

func TestClassifyMixedConfig(t *testing.T) {
	testEnv(t, mixedConfig, mixedCredentials)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	wantNames := []string{"chain", "dev", "foreign", "iam-user", "native", "old", "partial", "quoted", "static", "wrapper"}
	if !reflect.DeepEqual(cfg.ProfileNames, wantNames) {
		t.Errorf("profile names = %v, want %v", cfg.ProfileNames, wantNames)
	}
	if !reflect.DeepEqual(cfg.SessionNames, []string{"corp", "corp-admin"}) {
		t.Errorf("session names = %v", cfg.SessionNames)
	}

	tests := []struct {
		name    string
		kind    Kind
		sso     SSOTarget
		alias   string
		account string
	}{
		{name: "dev", kind: KindSSO, sso: SSOTarget{"corp", "111111111111", "admin"}, account: "111111111111"},
		{name: "quoted", kind: KindSSO, sso: SSOTarget{"corp", "222222222222", "Read Only"}, account: "222222222222"},
		{name: "native", kind: KindSSO, sso: SSOTarget{"corp-admin", "333333333333", "poweruser"}, account: "333333333333"},
		{name: "chain", kind: KindSDK, account: "444444444444"},
		{name: "foreign", kind: KindSDK},
		{name: "iam-user", kind: KindSDK},
		{name: "static", kind: KindSDK},
		{name: "wrapper", kind: KindAlias, alias: "chain"},
		{name: "old", kind: KindInvalid},
		{name: "partial", kind: KindInvalid},
	}
	for _, tt := range tests {
		p, err := cfg.Profile(tt.name)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if p.Kind != tt.kind || p.SSO != tt.sso || p.AliasOf != tt.alias {
			t.Errorf("%s: got kind %v sso %+v alias %q, want kind %v sso %+v alias %q", tt.name, p.Kind, p.SSO, p.AliasOf, tt.kind, tt.sso, tt.alias)
		}
		if got := p.AccountID(); got != tt.account {
			t.Errorf("%s: AccountID = %q, want %q", tt.name, got, tt.account)
		}
		if (p.Kind == KindInvalid) != (p.Err != nil) {
			t.Errorf("%s: Err = %v", tt.name, p.Err)
		}
	}

	old, _ := cfg.Profile("old")
	if !errors.Is(old.Err, ErrOldFormat) {
		t.Errorf("old profile error %v does not point at sso migrate", old.Err)
	}

	if p, err := cfg.ProfileForAccount("333333333333"); err != nil || p.Name != "native" {
		t.Errorf("ProfileForAccount = %v, %v", p, err)
	}
	if _, err := cfg.ProfileForAccount("999999999999"); err == nil {
		t.Error("ProfileForAccount found an unknown account")
	}

	s, err := cfg.Session("corp")
	if err != nil || s.StartURL != "https://example-corp.awsapps.com/start" || s.Region != "sa-east-1" {
		t.Errorf("Session(corp) = %+v, %v", s, err)
	}
	if keyValue(s.Section, "aws_fuzzy_firefox_color") != "blue" {
		t.Error("session browser keys are not reachable")
	}
	if _, err := cfg.Session("missing"); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("Session(missing) error = %v", err)
	}
}

func TestLoadWithoutFiles(t *testing.T) {
	dir := testEnv(t, "", "")
	t.Setenv("AWS_CONFIG_FILE", dir+"/nope")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", dir+"/nope2")
	cfg, err := Load()
	if err != nil || len(cfg.ProfileNames) != 0 {
		t.Fatalf("Load() = %+v, %v", cfg, err)
	}
}
