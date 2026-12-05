package ssm_plugin

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
)

// This file has no build tag although only the embedplugin build calls
// extractPlugin: it is plain file handling, and without a tag its tests run
// in every build.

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
