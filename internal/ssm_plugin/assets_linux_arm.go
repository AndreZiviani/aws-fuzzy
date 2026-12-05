//go:build embedplugin

package ssm_plugin

import (
	"embed"
)

//go:embed assets/plugin/linux_arm/session-manager-plugin
var assets embed.FS
