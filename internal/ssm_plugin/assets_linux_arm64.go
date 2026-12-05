//go:build embedplugin

package ssm_plugin

import (
	"embed"
)

//go:embed assets/plugin/linux_arm64/session-manager-plugin
var assets embed.FS
