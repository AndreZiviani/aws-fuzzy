//go:build embedplugin

package ssm_plugin

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func checkExtracted(t *testing.T, path, got string, want []byte) {
	t.Helper()
	if got != path {
		t.Fatalf("returned path %q, want %q", got, path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, want) {
		t.Errorf("content %q, want %q", content, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Errorf("mode %v, want 0755", info.Mode().Perm())
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*"))
	if len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}
}

func TestExtractPluginWritesMissingCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-manager-plugin")
	got, err := extractPlugin(path, []byte("plugin v2"))
	if err != nil {
		t.Fatal(err)
	}
	checkExtracted(t, path, got, []byte("plugin v2"))
}

func TestExtractPluginReplacesOtherCopy(t *testing.T) {
	newPlugin := []byte("plugin v2")
	cases := []struct {
		name    string
		content []byte
		mode    os.FileMode
	}{
		{"older release, other size", []byte("plugin v1, a longer build"), 0o755},
		{"older release, same size", []byte("plugin v1"), 0o755},
		{"same content, not executable", newPlugin, 0o644},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && c.mode == 0o644 {
				t.Skip("no executable bit on windows")
			}
			path := filepath.Join(t.TempDir(), "session-manager-plugin")
			if err := os.WriteFile(path, c.content, c.mode); err != nil {
				t.Fatal(err)
			}
			got, err := extractPlugin(path, newPlugin)
			if err != nil {
				t.Fatal(err)
			}
			checkExtracted(t, path, got, newPlugin)
		})
	}
}

func TestExtractPluginKeepsMatchingCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-manager-plugin")
	plugin := []byte("plugin v2")
	if err := os.WriteFile(path, plugin, 0o755); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := extractPlugin(path, plugin)
	if err != nil {
		t.Fatal(err)
	}
	checkExtracted(t, path, got, plugin)
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("a matching copy was rewritten")
	}
}

// TestRunningPluginHelper stands in for a running plugin: it blocks until
// its stdin is closed.
func TestRunningPluginHelper(t *testing.T) {
	if os.Getenv("SSM_PLUGIN_TEST_HELPER") != "1" {
		t.Skip("helper process only")
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestExtractPluginReplacesRunningCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows does not allow replacing a running executable")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "session-manager-plugin")
	if err := os.WriteFile(path, old, 0o755); err != nil {
		t.Fatal(err)
	}

	running := exec.Command(path, "-test.run=^TestRunningPluginHelper$")
	running.Env = append(os.Environ(), "SSM_PLUGIN_TEST_HELPER=1")
	stdin, err := running.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}

	got, err := extractPlugin(path, []byte("plugin v2"))
	if err != nil {
		t.Errorf("replacing a running copy: %v", err)
	} else {
		checkExtracted(t, path, got, []byte("plugin v2"))
	}

	_ = stdin.Close()
	if err := running.Wait(); err != nil {
		t.Errorf("the running copy failed: %v", err)
	}
}
