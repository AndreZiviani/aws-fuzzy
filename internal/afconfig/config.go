// Package afconfig stores the aws-fuzzy user configuration (browser choice).
package afconfig

import (
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

const (
	// AppName names the configuration folder, ~/.aws-fuzzy.
	AppName = "aws-fuzzy"
	// KeyPrefix prefixes aws-fuzzy specific keys in the AWS config file,
	// for example aws_fuzzy_firefox_color.
	KeyPrefix = "aws_fuzzy"
)

type Config struct {
	DefaultBrowser string
	// used to override the builtin filepaths for custom installation locations
	CustomBrowserPath    string
	CustomSSOBrowserPath string
}

func NewLoadedConfig() (Config, error) {
	var cfg Config
	err := cfg.Load()
	return cfg, err
}

// SetupConfigFolder creates the configuration folder when it is missing.
func SetupConfigFolder() error {
	configFolder, err := ConfigFolder()
	if err != nil {
		return err
	}
	return os.MkdirAll(configFolder, 0700)
}

// ConfigFolder returns ~/.aws-fuzzy.
func ConfigFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "."+AppName), nil
}

func configFilePath() (string, error) {
	configFolder, err := ConfigFolder()
	if err != nil {
		return "", err
	}
	return filepath.Join(configFolder, "config"), nil
}

// Load reads the configuration file. Keys this version no longer knows, such
// as the AppName, Keyring or Ordering of older versions, are ignored and
// dropped at the next Save.
func (c *Config) Load() error {
	path, err := configFilePath()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	_, err = toml.NewDecoder(file).Decode(c)
	return err
}

func (c *Config) Save() error {
	path, err := configFilePath()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return toml.NewEncoder(file).Encode(c)
}
