// Package config resolves the controller data directory and listen address.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// DefaultListen is the loopback HTTPS port used on first run.
	DefaultListen = "127.0.0.1:7443"
	dbFileName    = "order.db"
	configName    = "config.json"
)

// Config is the on-disk controller configuration included in a self-backup.
type Config struct {
	DataDir        string `json:"data_dir"`
	Listen         string `json:"listen"`
	TLS            bool   `json:"tls"`
	ControllerName string `json:"controller_name"`
}

// DBPath returns the SQLite file inside a data directory.
func DBPath(dataDir string) string {
	return filepath.Join(dataDir, dbFileName)
}

// Path returns the config file inside a data directory.
func Path(dataDir string) string {
	return filepath.Join(dataDir, configName)
}

// Load reads config.json. A missing file is not an error; ok is false.
func Load(dataDir string) (Config, bool, error) {
	b, err := os.ReadFile(Path(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, false, fmt.Errorf("parse config.json: %w", err)
	}
	return cfg, true, nil
}

// Save writes config.json with mode 0600.
func Save(cfg Config) error {
	if cfg.DataDir == "" {
		return errors.New("config data_dir is required")
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return writeFileAtomic(Path(cfg.DataDir), b, 0o600)
}

// Ensure loads or creates a default config for dataDir.
func Ensure(dataDir string) (Config, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return Config{}, err
	}
	cfg, ok, err := Load(abs)
	if err != nil {
		return Config{}, err
	}
	if !ok {
		cfg = Config{
			DataDir:        abs,
			Listen:         DefaultListen,
			TLS:            true,
			ControllerName: "primary",
		}
		if err := Save(cfg); err != nil {
			return Config{}, err
		}
		return cfg, nil
	}
	if cfg.DataDir == "" {
		cfg.DataDir = abs
	}
	if cfg.Listen == "" {
		cfg.Listen = DefaultListen
	}
	if cfg.ControllerName == "" {
		cfg.ControllerName = "primary"
	}
	return cfg, nil
}

// ValidateListen rejects plain HTTP on a non-loopback address.
func ValidateListen(listen string, tlsOn bool) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("listen address: %w", err)
	}
	if port == "" {
		return errors.New("listen port is required")
	}
	if !tlsOn && !IsLoopbackHost(host) {
		return errors.New("plain HTTP is only allowed on a loopback address")
	}
	return nil
}

// IsLoopbackHost reports whether host is localhost or a loopback IP.
func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// FirstWritable returns the first candidate directory that can be created and written.
func FirstWritable(candidates []string) (string, error) {
	var last error
	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}
		if err := os.MkdirAll(c, 0o700); err != nil {
			last = err
			continue
		}
		f, err := os.CreateTemp(c, ".write-test-*")
		if err != nil {
			last = err
			continue
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return c, nil
	}
	if last == nil {
		last = errors.New("no writable data directory")
	}
	return "", last
}

// DefaultDataDir picks %ProgramData%\Order on Windows, /var/lib/order for root,
// and an XDG data dir otherwise, falling back to a directory next to the executable.
func DefaultDataDir() (string, error) {
	return FirstWritable(dataDirCandidates())
}

// DefaultAgentDir is separate from the controller database.
func DefaultAgentDir() (string, error) {
	return FirstWritable(agentDirCandidates())
}

func dataDirCandidates() []string {
	var out []string
	if runtime.GOOS == "windows" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			out = append(out, filepath.Join(pd, "Order"))
		}
	} else if os.Geteuid() == 0 {
		out = append(out, "/var/lib/order")
	} else if dir := xdgData(); dir != "" {
		out = append(out, filepath.Join(dir, "order"))
	}
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), "order-data"))
	}
	return out
}

func agentDirCandidates() []string {
	var out []string
	if runtime.GOOS == "windows" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			out = append(out, filepath.Join(pd, "Order", "agent"))
		}
	} else if dir := xdgData(); dir != "" {
		out = append(out, filepath.Join(dir, "order-agent"))
	}
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), "agent-data"))
	}
	return out
}

func xdgData() string {
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share")
}

// ReadSecretFile reads a passphrase or password file, stripping a trailing newline and a UTF-8 BOM.
func ReadSecretFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	b = bytesTrimBOM(b)
	s := strings.TrimRight(string(b), "\r\n")
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("secret file %s is empty", path)
	}
	return s, nil
}

func bytesTrimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
