//go:build embedplugin

package ssm_plugin

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/AndreZiviani/aws-fuzzy/internal/afconfig"
)

// The binary itself is embedded by the assets_<os>_<arch>.go file of the
// target. It is split per target so that a build does not carry the plugins
// of the other platforms. A missing binary is a compile error: run
// update_assets.sh first.

// GetAsset returns asset file.
func GetAsset(filename string) ([]byte, error) {
	return assets.ReadFile("assets/" + filename)
}

// GetSsmPlugin returns the embedded aws ssm plugin.
func GetSsmPlugin() ([]byte, error) {
	return GetAsset(getSSMPluginKey())
}

func getSSMPluginKey() string {
	return fmt.Sprintf("plugin/%s_%s/%s",
		strings.ToLower(runtime.GOOS), strings.ToLower(runtime.GOARCH), GetSsmPluginName())
}

// ExtractAssets writes the embedded plugin to the aws-fuzzy config folder,
// replacing any other copy found there, and returns its path.
func ExtractAssets() (string, error) {
	plugin, err := GetSsmPlugin()
	if err != nil {
		return "", err
	}

	configDir, err := afconfig.ConfigFolder()
	if err != nil {
		return "", err
	}
	return extractPlugin(filepath.Join(configDir, GetSsmPluginName()), plugin)
}

// extractPlugin makes path an executable file holding exactly plugin. A copy
// that already matches is left alone. Anything else, such as the plugin of an
// older aws-fuzzy release, is replaced through a temporary file renamed over
// path, never rewritten in place, so a copy that is running at the time is
// not disturbed.
func extractPlugin(path string, plugin []byte) (string, error) {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, plugin) {
		info, err := os.Stat(path)
		if err == nil && (runtime.GOOS == "windows" || info.Mode().Perm()&0o100 != 0) {
			return path, nil
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return "", err
	}
	// after a successful rename the temporary name no longer exists
	defer func() { _ = os.Remove(tmp.Name()) }()

	if _, err := tmp.Write(plugin); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}
