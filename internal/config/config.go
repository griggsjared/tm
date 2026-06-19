package config

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sethvargo/go-envconfig"
	yaml "gopkg.in/yaml.v3"

	"github.com/griggsjared/tm/internal/session"
)

type Config struct {
	Debug              bool
	TmuxPath           string
	FzfPath            string
	PreDefinedSessions []session.PreDefinedSession
	SmartDirectories   []session.SmartDirectory
}

func New(debug bool, tmuxPath, fzfPath string, preDefinedSessions []session.PreDefinedSession, smartDirectories []session.SmartDirectory) *Config {
	return &Config{
		Debug:              debug,
		TmuxPath:           tmuxPath,
		FzfPath:            fzfPath,
		PreDefinedSessions: preDefinedSessions,
		SmartDirectories:   smartDirectories,
	}
}

func Load() (*Config, error) {
	envConfig, err := loadConfigFromEnv()
	if err != nil {
		return nil, err
	}

	defaultConfigPath, err := defaultConfigPath()
	if err != nil {
		return nil, err
	}

	configPath, err := expandHomeDir(envConfig.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("config path: %w", err)
	}
	if configPath != "" {
		configPath = filepath.Clean(configPath)
	}
	if configPath == "" {
		configPath = defaultConfigPath
	}

	fileConfig, err := loadConfigFromConfigFile(configPath, defaultConfigPath)
	if err != nil {
		return nil, err
	}

	preDefinedSessions := make([]session.PreDefinedSession, len(fileConfig.PreDefinedSessions))
	for i, pd := range fileConfig.PreDefinedSessions {
		preDefinedSessions[i] = session.PreDefinedSession{
			Dir:     pd.Dir,
			Name:    pd.Name,
			Aliases: pd.Aliases,
		}
	}

	smartDirectories := make([]session.SmartDirectory, len(fileConfig.SmartDirectories))
	for i, sd := range fileConfig.SmartDirectories {
		smartDirectories[i] = session.SmartDirectory{
			Dir: sd,
		}
	}

	return New(
		envConfig.Debug,
		resolveBinaryPath(envConfig.TmuxPath, "tmux"),
		resolveBinaryPath(envConfig.FzfPath, "fzf"),
		preDefinedSessions,
		smartDirectories,
	), nil
}

func resolveBinaryPath(envPath, binaryName string) string {
	if envPath != "" {
		if _, err := os.Stat(envPath); err == nil {
			return envPath
		}
		return ""
	}
	if path, err := exec.LookPath(binaryName); err == nil {
		return path
	}
	return ""
}

type envConfig struct {
	Debug      bool   `env:"TM_DEBUG"`
	TmuxPath   string `env:"TM_TMUX_PATH"`
	FzfPath    string `env:"TM_FZF_PATH"`
	ConfigPath string `env:"TM_CONFIG_PATH"`
}

func loadConfigFromEnv() (*envConfig, error) {
	ctx := context.Background()
	var c envConfig
	if err := envconfig.Process(ctx, &c); err != nil {
		return nil, err
	}

	return &c, nil
}

type fileConfig struct {
	PreDefinedSessions []struct {
		Dir     string   `yaml:"dir"`
		Name    string   `yaml:"name"`
		Aliases []string `yaml:"aliases"`
	} `yaml:"sessions"`
	SmartDirectories []string `yaml:"smart_directories"`
}

func loadConfigFromConfigFile(path, defaultPath string) (*fileConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if path != defaultPath {
				return nil, fmt.Errorf("config file does not exist: %w", err)
			}
			return createDefaultConfigFile(defaultPath)
		}
		return nil, fmt.Errorf("config file is inaccessible: %w", err)
	}

	var c fileConfig
	if err := yaml.Unmarshal(content, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func createDefaultConfigFile(path string) (*fileConfig, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		return nil, err
	}
	return &fileConfig{}, nil
}

func expandHomeDir(path string) (string, error) {
	if strings.HasPrefix(path, "~") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand ~: %w", err)
		}
		return strings.Replace(path, "~", homeDir, 1), nil
	}
	return path, nil
}

func defaultConfigPath() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine home directory: %w", err)
	}
	return filepath.Join(homeDir, ".config", "tm", "config.yaml"), nil
}
