//go:build embedplugin

package ssm_plugin

import (
	"fmt"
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
