package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/a5c/order/internal/config"
	"github.com/a5c/order/internal/telemetry"
	"github.com/a5c/order/internal/version"
)

type agentConfig struct {
	Server    string `json:"server"`
	Token     string `json:"token"`
	Insecure  bool   `json:"insecure"`
	KopiaPath string `json:"kopia_path,omitempty"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "order-agent:", err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: order-agent enroll|run|version")
	}
	switch args[0] {
	case "enroll":
		return enroll(args[1:])
	case "run":
		return runLoop(args[1:])
	case "version", "-version", "--version":
		fmt.Println("order-agent", version.Version)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func enroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	server := fs.String("server", "", "controller base URL")
	token := fs.String("token", "", "enrollment token")
	dataDir := fs.String("data-dir", "", "agent data directory")
	insecure := fs.Bool("insecure", false, "skip TLS verification")
	strict := fs.Bool("strict-tls", false, "require a trusted certificate even for loopback")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *server == "" || *token == "" {
		return errors.New("--server and --token are required")
	}
	dir, err := agentDir(*dataDir)
	if err != nil {
		return err
	}
	base := strings.TrimRight(*server, "/")
	skip := *insecure || (!*strict && loopbackURL(base))
	host, _ := os.Hostname()
	body, _ := json.Marshal(map[string]string{"token": *token, "hostname": host})
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1/agent/enroll", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(skip).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusCreated {
		return fmt.Errorf("enroll failed: %s: %s", res.Status, strings.TrimSpace(string(raw)))
	}
	var out struct {
		AgentID string `json:"agent_id"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	cfg := agentConfig{Server: base, Token: out.Token, Insecure: skip}
	if err := saveConfig(dir, cfg); err != nil {
		return err
	}
	fmt.Printf("enrolled agent %s\n", out.AgentID)
	fmt.Printf("config %s\n", filepath.Join(dir, "agent.json"))
	return nil
}

func runLoop(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "agent data directory")
	interval := fs.Duration("interval", 60*time.Second, "time between reports")
	once := fs.Bool("once", false, "send one report and exit")
	kopiaBin := fs.String("kopia", "", "path to kopia or kopia.exe (default: next to this program, then PATH)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir, err := agentDir(*dataDir)
	if err != nil {
		return err
	}
	cfg, err := loadAgentConfig(dir)
	if err != nil {
		return err
	}
	if *interval < 5*time.Second {
		*interval = 5 * time.Second
	}
	if *kopiaBin != "" {
		cfg.KopiaPath = *kopiaBin
		if err := saveConfig(dir, cfg); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := reportOnce(ctx, cfg); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "reported telemetry")
	if err := tryJob(ctx, cfg, dir); err != nil {
		fmt.Fprintln(os.Stderr, "job:", err.Error())
	}
	if *once {
		return nil
	}
	tele := time.NewTicker(*interval)
	jobs := time.NewTicker(5 * time.Second)
	defer tele.Stop()
	defer jobs.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tele.C:
			if err := reportOnce(ctx, cfg); err != nil {
				fmt.Fprintln(os.Stderr, "report:", err.Error())
			}
		case <-jobs.C:
			if err := tryJob(ctx, cfg, dir); err != nil {
				fmt.Fprintln(os.Stderr, "job:", err.Error())
			}
		}
	}
}

func reportOnce(ctx context.Context, cfg agentConfig) error {
	rep, err := telemetry.Collect(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Server+"/api/v1/agent/report", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	res, err := httpClient(cfg.Insecure).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return fmt.Errorf("report failed: %s: %s", res.Status, strings.TrimSpace(string(raw)))
	}
	return nil
}

func agentDir(flagDir string) (string, error) {
	if flagDir != "" {
		if err := os.MkdirAll(flagDir, 0o700); err != nil {
			return "", err
		}
		return flagDir, nil
	}
	if v := os.Getenv("ORDER_AGENT_DIR"); v != "" {
		if err := os.MkdirAll(v, 0o700); err != nil {
			return "", err
		}
		return v, nil
	}
	return config.DefaultAgentDir()
}

func saveConfig(dir string, cfg agentConfig) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "agent.json"), append(b, '\n'), 0o600)
}

func loadAgentConfig(dir string) (agentConfig, error) {
	b, err := os.ReadFile(filepath.Join(dir, "agent.json"))
	if err != nil {
		return agentConfig{}, fmt.Errorf("read agent config: %w (run enroll first)", err)
	}
	var cfg agentConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return agentConfig{}, err
	}
	if cfg.Server == "" || cfg.Token == "" {
		return agentConfig{}, errors.New("agent config is incomplete")
	}
	return cfg, nil
}

func loopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if config.IsLoopbackHost(host) {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func httpClient(insecure bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}
	return &http.Client{Timeout: 30 * time.Second, Transport: tr}
}
