package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type ServerConfig struct {
	Server struct {
		Host           string   `yaml:"host"`
		Port           int      `yaml:"port"`
		TrustedProxies []string `yaml:"trusted_proxies"`
		ClientIPHeader string   `yaml:"client_ip_header"`
		SetupToken     string   `yaml:"setup_token"`
	} `yaml:"server"`
	TLS struct {
		CertFile   string `yaml:"cert_file"`
		KeyFile    string `yaml:"key_file"`
		AcmeDomain string `yaml:"acme_domain"`
		AcmeEmail  string `yaml:"acme_email"`
	} `yaml:"tls"`
	Log struct {
		Level string `yaml:"level"`
	} `yaml:"log"`
}

type AgentConfig struct {
	Server struct {
		Host string `yaml:"host"`
		Port int    `yaml:"port"`
		TLS  bool   `yaml:"tls"`
	} `yaml:"server"`
	Agent struct {
		ID           string `yaml:"id"`
		Token        string `yaml:"token"`
		AutoUpdate   bool   `yaml:"auto_update"`
		UpdateSource string `yaml:"update_source,omitempty"` // auto | controller | github
		UpdateMirror string `yaml:"update_mirror,omitempty"` // optional https:// GitHub mirror prefix
	} `yaml:"agent"`
	Report struct {
		IntervalSec      int      `yaml:"interval_sec"`
		NetInterfaces    []string `yaml:"net_interfaces,omitempty"`
		IgnoreInterfaces []string `yaml:"ignore_interfaces,omitempty"`
	} `yaml:"report"`
}

// DataPaths holds the categorized directories created beside the executable.
type DataPaths struct {
	Root    string
	DB      string
	Logs    string
	Exports string
	Agents  string
	Backups string
	Certs   string
	Tmp     string
}

const DefaultPort = 28080

func DefaultServerConfig() ServerConfig {
	var cfg ServerConfig
	cfg.Server.Host = "0.0.0.0"
	cfg.Server.Port = DefaultPort
	cfg.Log.Level = "info"
	return cfg
}

func DefaultAgentConfig() AgentConfig {
	var cfg AgentConfig
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = DefaultPort
	cfg.Server.TLS = false
	cfg.Report.IntervalSec = 2
	return cfg
}

// ExecutableDir returns the directory containing the running binary.
func ExecutableDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}

// EnsureDataDirs creates the categorized pharos-data directory tree beside the binary
// (or at overrideRoot when explicitly provided).
func EnsureDataDirs(overrideRoot string) (DataPaths, error) {
	root := overrideRoot
	if root == "" {
		exeDir, err := ExecutableDir()
		if err != nil {
			return DataPaths{}, err
		}
		root = filepath.Join(exeDir, "pharos-data")
	}

	paths := DataPaths{
		Root:    root,
		DB:      filepath.Join(root, "db"),
		Logs:    filepath.Join(root, "logs"),
		Exports: filepath.Join(root, "exports"),
		Agents:  filepath.Join(root, "agents"),
		Backups: filepath.Join(root, "backups"),
		Certs:   filepath.Join(root, "certs"),
		Tmp:     filepath.Join(root, "tmp"),
	}

	for _, dir := range []string{paths.Root, paths.Exports, paths.Agents, paths.Tmp} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return DataPaths{}, fmt.Errorf("create data directory %s: %w", dir, err)
		}
	}
	// Restrict DB, Logs, Backups and Certs directories to owner-only so other local users cannot read tokens/hashes/keys.
	for _, dir := range []string{paths.DB, paths.Logs, paths.Backups, paths.Certs} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return DataPaths{}, fmt.Errorf("create private data directory %s: %w", dir, err)
		}
		_ = os.Chmod(dir, 0o700)
	}

	return paths, nil
}

// resolveConfigFile finds config.yml if path is empty, looking next to the binary first,
// then in the current working directory.
func resolveConfigFile(explicitPath string) (string, bool, error) {
	if explicitPath != "" {
		if _, err := os.Stat(explicitPath); err != nil {
			return "", false, fmt.Errorf("config file %s: %w", explicitPath, err)
		}
		return explicitPath, true, nil
	}

	var candidates []string
	if exeDir, err := ExecutableDir(); err == nil {
		candidates = append(candidates, filepath.Join(exeDir, "config.yml"))
	}
	candidates = append(candidates, "config.yml")

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, true, nil
		}
	}
	return "", false, nil
}

func LoadServerConfig(explicitPath string) (ServerConfig, string, error) {
	cfg := DefaultServerConfig()
	path, found, err := resolveConfigFile(explicitPath)
	if err != nil {
		return cfg, "", err
	}
	if !found {
		return cfg, "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, path, fmt.Errorf("read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, path, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Server.Host == "" {
		cfg.Server.Host = "0.0.0.0"
	}
	if cfg.Server.Port <= 0 {
		cfg.Server.Port = DefaultPort
	}
	if cfg.Log.Level == "" {
		cfg.Log.Level = "info"
	}
	return cfg, path, nil
}

func LoadAgentConfig(explicitPath string) (AgentConfig, string, error) {
	cfg := DefaultAgentConfig()
	path, found, err := resolveConfigFile(explicitPath)
	if err != nil {
		return cfg, "", err
	}
	if !found {
		return cfg, "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, path, fmt.Errorf("read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, path, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Server.Host == "" {
		cfg.Server.Host = "127.0.0.1"
	}
	if cfg.Server.Port <= 0 {
		cfg.Server.Port = DefaultPort
	}
	if cfg.Report.IntervalSec <= 0 {
		cfg.Report.IntervalSec = 2
	}
	return cfg, path, nil
}

func (c AgentConfig) Validate() error {
	if c.Server.Host == "" {
		return errors.New("server.host is required")
	}
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return errors.New("server.port must be between 1 and 65535")
	}
	if c.Agent.ID == "" {
		return errors.New("agent.id is required")
	}
	if c.Agent.Token == "" {
		return errors.New("agent.token is required")
	}
	return nil
}
