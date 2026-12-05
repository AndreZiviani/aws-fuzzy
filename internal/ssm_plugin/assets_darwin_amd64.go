//go:build embedplugin

package ssm_plugin

import (
	"embed"
)

//go:embed assets/plugin/darwin_amd64/session-manager-plugin
var assets embed.FS
