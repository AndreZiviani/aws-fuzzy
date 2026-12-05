package afconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadIgnoresAndSaveDropsRetiredKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := SetupConfigFolder(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".aws-fuzzy", "config")
	old := `AppName = "aws-fuzzy"
AppNameConfig = "aws_fuzzy"
DefaultBrowser = "FIREFOX"
CustomBrowserPath = "/opt/firefox"
CustomSSOBrowserPath = ""
Ordering = ""
ExportCredentialSuffix = ""

[Keyring]
  Backend = "keychain"
`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := NewLoadedConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultBrowser != "FIREFOX" || cfg.CustomBrowserPath != "/opt/firefox" {
		t.Fatalf("loaded %+v", cfg)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"AppName", "Ordering", "ExportCredentialSuffix", "Keyring"} {
		if strings.Contains(string(b), gone) {
			t.Errorf("saved config still has %s:\n%s", gone, b)
		}
	}
}
