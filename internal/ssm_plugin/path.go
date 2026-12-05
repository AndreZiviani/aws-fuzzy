//go:build !embedplugin

package ssm_plugin

import (
	"errors"
	"fmt"
	"os/exec"
)

// ErrPluginNotFound is returned when the build embeds no plugin and none is
// installed.
var ErrPluginNotFound = errors.New("session-manager-plugin not found on PATH")

// ExtractAssets returns the path of the session-manager-plugin found on PATH.
// This build embeds no plugin, so nothing is extracted, and the name is kept
// only so that callers are the same in both builds.
func ExtractAssets() (string, error) {
	path, err := exec.LookPath(GetSsmPluginName())
	if err != nil {
		return "", fmt.Errorf("%w; either install the AWS Session Manager plugin "+
			"(https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html), "+
			"or build aws-fuzzy with the embedplugin tag after running internal/ssm_plugin/update_assets.sh "+
			"(release binaries already embed it)", ErrPluginNotFound)
	}
	return path, nil
}
