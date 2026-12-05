package awsprofile

import (
	"fmt"
	neturl "net/url"
	"os"

	"github.com/AndreZiviani/aws-fuzzy/internal/afconfig"
	gbrowser "github.com/fwdcloudsec/granted/pkg/browser"
	"github.com/fwdcloudsec/granted/pkg/forkprocess"
	glauncher "github.com/fwdcloudsec/granted/pkg/launcher"
	"gopkg.in/ini.v1"
)

// BrowserTarget says which browser container a URL opens in: the sso-session
// for SSO logins, the profile for the console. Section holds the optional
// aws_fuzzy_firefox_color and aws_fuzzy_firefox_icon keys.
type BrowserTarget struct {
	Container string
	Section   *ini.Section
}

// launcher is the part of the granted launchers used here.
type launcher interface {
	LaunchCommand(url string, profile string) ([]string, error)
}

func LaunchBrowser(url string, target BrowserTarget, printOnly bool) error {
	cfg, err := afconfig.NewLoadedConfig()
	if err != nil {
		return err
	}

	browserPath := cfg.CustomBrowserPath
	if browserPath == "" && cfg.DefaultBrowser != gbrowser.StdoutKey {
		return fmt.Errorf("default browser not configured. run `aws-fuzzy sso browser` to configure")
	}

	containerName := target.Container
	var l launcher
	finalUrl := url

	switch cfg.DefaultBrowser {
	case gbrowser.ChromeKey:
		l = glauncher.ChromeProfile{
			BrowserType:    gbrowser.ChromeKey,
			ExecutablePath: browserPath,
		}
	case gbrowser.BraveKey:
		l = glauncher.ChromeProfile{
			BrowserType:    gbrowser.BraveKey,
			ExecutablePath: browserPath,
		}
	case gbrowser.EdgeKey:
		l = glauncher.ChromeProfile{
			BrowserType:    gbrowser.EdgeKey,
			ExecutablePath: browserPath,
		}
	case gbrowser.ChromiumKey:
		l = glauncher.ChromeProfile{
			BrowserType:    gbrowser.ChromiumKey,
			ExecutablePath: browserPath,
		}
	case gbrowser.FirefoxKey:
		l = glauncher.Firefox{
			ExecutablePath: browserPath,
		}

		// https://github.com/onebytegone/granted-containers/blob/main/src/opener/parser.ts#L14
		// allowed colors: "blue", "turquoise", "green", "yellow", "orange", "red", "pink", "purple"
		// allowed icons: "fingerprint", "briefcase", "dollar", "cart", "circle", "gift", "vacation",
		// "food", "fruit", "pet", "tree", "chill"
		color := keyValue(target.Section, afconfig.KeyPrefix+"_firefox_color")
		icon := keyValue(target.Section, afconfig.KeyPrefix+"_firefox_icon")

		finalUrl = fmt.Sprintf("ext+granted-containers:name=%s&url=%s&color=%s&icon=%s", containerName, neturl.QueryEscape(url), color, icon)
	case gbrowser.SafariKey:
		l = glauncher.Safari{}
	case gbrowser.ArcKey:
		l = glauncher.Arc{}
	case gbrowser.FirefoxDevEditionKey:
		l = glauncher.FirefoxDevEdition{
			ExecutablePath: browserPath,
		}
	case gbrowser.StdoutKey:
		fmt.Println(finalUrl)
		return nil
	default:
		l = glauncher.Open{}
	}

	if printOnly {
		fmt.Println(finalUrl)
	} else {
		// now build the actual command to run - e.g. 'firefox --new-tab <URL>'
		args, err := l.LaunchCommand(finalUrl, containerName)
		if err != nil {
			return err
		}

		cmd, err := forkprocess.New(args...)
		if err != nil {
			return err
		}
		err = cmd.Start()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Granted was unable to open a browser session automatically: %s", err.Error())
			fmt.Fprintf(os.Stderr, "\nOpen session manually using the following url:\n")
			return err
		}
	}
	return nil
}
