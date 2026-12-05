package ssm_plugin

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	wraperror "github.com/gjbae1212/go-wraperror"
)

// The plugin comes from one of two places, chosen at build time:
//
//   - built with the embedplugin tag: the binary for the target is embedded
//     (see embed.go and the assets_<os>_<arch>.go files) and ExtractAssets
//     writes it to the aws-fuzzy config folder;
//   - built without it: nothing is embedded and ExtractAssets looks for a
//     session-manager-plugin on PATH (see path.go).
//
// RunPlugin does not care which.

// GetSsmPluginName returns filename for aws ssm plugin.
func GetSsmPluginName() string {
	if strings.ToLower(runtime.GOOS) == "windows" {
		return "session-manager-plugin.exe"
	}
	return "session-manager-plugin"
}

// RunPlugin runs the session manager plugin with args, wired to the terminal.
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
