package ssm_plugin

import (
	//	"embed"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/AndreZiviani/aws-fuzzy/internal/afconfig"
	wraperror "github.com/gjbae1212/go-wraperror"
)

/*
// we dont want to include ssm plugin from different architectures
// so assets is defined per arch/os
// more info: https://www.digitalocean.com/community/tutorials/building-go-applications-for-different-operating-systems-and-architectures#using-goos-and-goarch-filename-suffixes

var assets embed.FS
*/

// GetAsset returns asset file.
func GetAsset(filename string) ([]byte, error) {
	return assets.ReadFile("assets/" + filename)
}

// GetSsmPluginName returns filename for aws ssm plugin.
func GetSsmPluginName() string {
	if strings.ToLower(runtime.GOOS) == "windows" {
		return "session-manager-plugin.exe"
	} else {
		return "session-manager-plugin"
	}
}

// GetSsmPlugin returns filepath for aws ssm plugin.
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

func RunPlugin(args ...string) error {
	process, err := ExtractAssets()
	if err != nil {
		return err
	}

	call := exec.Command(process, args...)
	call.Stderr = os.Stderr
	call.Stdout = os.Stdout
	call.Stdin = os.Stdin

	// ignore signal(sigint)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT)
	done := make(chan bool, 1)
	go func() {
		for {
			select {
			case <-sigs:
			case <-done:
				return
			}
		}
	}()
	defer close(done)

	// run subprocess
	if err := call.Run(); err != nil {
		return WrapError(err)
	}
	return nil
}

func WrapError(err error) error {
	if err != nil {
		// Get program counter and line number
		pc, _, line, _ := runtime.Caller(1)
		// Get function name from program counter
		fn := runtime.FuncForPC(pc).Name()
		// Refine function name
		details := strings.Split(fn, "/")
		fn = details[len(details)-1]
		// Build chain
		chainErr := wraperror.Error(err)
		return chainErr.Wrap(fmt.Errorf("[err][%s:%d]", fn, line))
	}
	return nil
}
