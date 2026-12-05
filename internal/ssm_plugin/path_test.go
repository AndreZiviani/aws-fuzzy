//go:build !embedplugin

package ssm_plugin

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestPathPluginHelper stands in for the plugin: it records its arguments in
// the file named by SSM_PLUGIN_TEST_ARGS and exits with SSM_PLUGIN_TEST_EXIT.
func TestPathPluginHelper(t *testing.T) {
	out := os.Getenv("SSM_PLUGIN_TEST_ARGS")
	if out == "" {
		t.Skip("helper process only")
	}
	idx := 0
	for i, a := range os.Args {
		if a == "--" {
			idx = i + 1
		}
	}
	if err := os.WriteFile(out, []byte(strings.Join(os.Args[idx:], "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SSM_PLUGIN_TEST_EXIT") == "failed" {
		os.Exit(3)
	}
	os.Exit(0)
}

// installFakePlugin puts a copy of the test binary named like the plugin in a
// new directory and makes that directory the whole of PATH.
func installFakePlugin(t *testing.T) (dir string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, GetSsmPluginName()), content, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return dir
}

func TestExtractAssetsFindsPluginOnPath(t *testing.T) {
	dir := installFakePlugin(t)
	got, err := ExtractAssets()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, GetSsmPluginName()); got != want {
		t.Errorf("path %q, want %q", got, want)
	}
}

func TestExtractAssetsWithoutPluginNamesBothRemedies(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := ExtractAssets()
	if !errors.Is(err, ErrPluginNotFound) {
		t.Fatalf("error %v, want ErrPluginNotFound", err)
	}
	for _, want := range []string{"install the AWS Session Manager plugin", "embedplugin", "update_assets.sh"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestRunPluginRunsPluginFromPath(t *testing.T) {
	installFakePlugin(t)
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("SSM_PLUGIN_TEST_ARGS", args)

	if err := RunPlugin("-test.run=^TestPathPluginHelper$", "--", "one", "two words"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "one\ntwo words" {
		t.Errorf("plugin got arguments %q", got)
	}
}

func TestRunPluginReportsPluginFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exit status is not checked on windows")
	}
	installFakePlugin(t)
	t.Setenv("SSM_PLUGIN_TEST_ARGS", filepath.Join(t.TempDir(), "args"))
	t.Setenv("SSM_PLUGIN_TEST_EXIT", "failed")

	if err := RunPlugin("-test.run=^TestPathPluginHelper$", "--"); err == nil {
		t.Error("a failing plugin gave no error")
	}
}

func TestRunPluginWithoutPlugin(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if err := RunPlugin("anything"); !errors.Is(err, ErrPluginNotFound) {
		t.Errorf("error %v, want ErrPluginNotFound", err)
	}
}
