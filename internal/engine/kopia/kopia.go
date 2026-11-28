// Package kopia drives the pinned Kopia 0.23.1 binary.
package kopia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/a5c/order/internal/engine"
)

// PinnedVersion is the Kopia release Order is tested against.
const PinnedVersion = "0.23.1"

// Runner executes kopia. Bin is an absolute or PATH-resolved executable.
type Runner struct {
	Bin string
	// VerifyPercent is the share of files snapshot verify downloads. 0 checks structure only.
	VerifyPercent int
}

func (r Runner) Name() string { return "kopia" }

// ResolveBinary finds kopia next to this executable, at configured, or on PATH.
func ResolveBinary(configured string) (string, error) {
	var candidates []string
	if configured != "" {
		candidates = append(candidates, configured)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, "kopia"), filepath.Join(dir, "kopia.exe"))
	}
	if p, err := exec.LookPath("kopia"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("kopia.exe"); err == nil {
		candidates = append(candidates, p)
	}
	var last error
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err != nil || st.IsDir() {
			last = err
			continue
		}
		out, err := exec.Command(c, "--version").CombinedOutput()
		if err != nil {
			last = fmt.Errorf("%s: %w", c, err)
			continue
		}
		if !VersionOK(string(out)) {
			last = fmt.Errorf("%s reports %q, want Kopia %s", c, strings.TrimSpace(string(out)), PinnedVersion)
			continue
		}
		return c, nil
	}
	if last == nil {
		last = errors.New("kopia binary not found")
	}
	return "", last
}

// VersionOK reports whether kopia --version output is the pinned release.
func VersionOK(output string) bool {
	line := strings.TrimSpace(output)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	return strings.HasPrefix(line, PinnedVersion+" ") || line == PinnedVersion
}

// Task is one Kopia operation the agent runs.
type Task struct {
	Kind        string
	RepoPath    string
	Password    string
	ConfigFile  string
	CacheDir    string
	SourcePath  string
	SnapshotID  string
	RestorePath string
	DatasetID   string
}

// Outcome is the result of a backup.
type Outcome struct {
	SnapshotID string
	Files      int64
	Bytes      int64
}

// Execute ensures the filesystem repository and runs the task.
func (r Runner) Execute(ctx context.Context, task Task, progress func(Progress)) (Outcome, error) {
	if r.Bin == "" {
		return Outcome{}, errors.New("kopia binary is not configured")
	}
	if task.Password == "" || task.RepoPath == "" || task.ConfigFile == "" {
		return Outcome{}, errors.New("repository path, password, and config file are required")
	}
	if err := os.MkdirAll(filepath.Dir(task.ConfigFile), 0o700); err != nil {
		return Outcome{}, err
	}
	if task.CacheDir != "" {
		if err := os.MkdirAll(task.CacheDir, 0o700); err != nil {
			return Outcome{}, err
		}
	}
	if err := r.ensureRepo(ctx, task, progress); err != nil {
		return Outcome{}, err
	}
	switch task.Kind {
	case "backup":
		return r.snapshot(ctx, task, progress)
	case "verify":
		return Outcome{SnapshotID: task.SnapshotID}, r.verify(ctx, task, progress)
	case "restore":
		if err := TargetIsRestorable(task.RestorePath); err != nil {
			return Outcome{}, err
		}
		return Outcome{SnapshotID: task.SnapshotID}, r.restore(ctx, task, progress)
	default:
		return Outcome{}, fmt.Errorf("unknown job kind %s", task.Kind)
	}
}

func (r Runner) Snapshot(ctx context.Context, ds engine.DatasetRef) (engine.Snapshot, error) {
	out, err := r.Execute(ctx, Task{
		Kind: "backup", RepoPath: ds.RepositoryPath, Password: ds.Password,
		ConfigFile: ds.ConfigFile, CacheDir: ds.CacheDir, SourcePath: ds.Path, DatasetID: ds.ID,
	}, nil)
	if err != nil {
		return engine.Snapshot{}, err
	}
	return engine.Snapshot{ID: out.SnapshotID, Engine: "kopia", Files: out.Files, Bytes: out.Bytes}, nil
}

func (r Runner) Verify(ctx context.Context, ds engine.DatasetRef, snapshotID string) error {
	_, err := r.Execute(ctx, Task{
		Kind: "verify", RepoPath: ds.RepositoryPath, Password: ds.Password,
		ConfigFile: ds.ConfigFile, CacheDir: ds.CacheDir, SnapshotID: snapshotID, DatasetID: ds.ID,
	}, nil)
	return err
}

func (r Runner) Restore(ctx context.Context, ds engine.DatasetRef, snapshotID, target string) error {
	_, err := r.Execute(ctx, Task{
		Kind: "restore", RepoPath: ds.RepositoryPath, Password: ds.Password,
		ConfigFile: ds.ConfigFile, CacheDir: ds.CacheDir, SnapshotID: snapshotID, RestorePath: target, DatasetID: ds.ID,
	}, nil)
	return err
}

func (r Runner) ensureRepo(ctx context.Context, task Task, progress func(Progress)) error {
	if st, err := os.Stat(task.ConfigFile); err == nil && st.Size() > 0 {
		if err := r.run(ctx, task, progress, "repository", "status"); err == nil {
			return nil
		}
	}
	if err := os.MkdirAll(task.RepoPath, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	marker := filepath.Join(task.RepoPath, "kopia.repository")
	args := []string{"repository"}
	if _, err := os.Stat(marker); err == nil {
		args = append(args, "connect", "filesystem", "--path", task.RepoPath)
	} else {
		args = append(args, "create", "filesystem", "--path", task.RepoPath)
	}
	if task.CacheDir != "" {
		args = append(args, "--cache-directory", task.CacheDir)
	}
	return r.run(ctx, task, progress, args...)
}

func (r Runner) snapshot(ctx context.Context, task Task, progress func(Progress)) (Outcome, error) {
	args := []string{"snapshot", "create", "--json", "--progress", task.SourcePath}
	if task.DatasetID != "" {
		args = append(args, "--tags", "order-dataset:"+task.DatasetID)
	}
	var stdout bytes.Buffer
	if err := r.runCapture(ctx, task, progress, &stdout, args...); err != nil {
		return Outcome{}, err
	}
	var parsed struct {
		ID        string `json:"id"`
		RootEntry struct {
			Summ struct {
				Size  int64 `json:"size"`
				Files int64 `json:"files"`
			} `json:"summ"`
		} `json:"rootEntry"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &parsed); err != nil {
		return Outcome{}, fmt.Errorf("parse kopia snapshot json: %w", err)
	}
	if parsed.ID == "" {
		return Outcome{}, errors.New("kopia snapshot did not return an id")
	}
	return Outcome{SnapshotID: parsed.ID, Files: parsed.RootEntry.Summ.Files, Bytes: parsed.RootEntry.Summ.Size}, nil
}

func (r Runner) verify(ctx context.Context, task Task, progress func(Progress)) error {
	pct := r.VerifyPercent
	if pct < 0 {
		pct = 0
	}
	return r.run(ctx, task, progress, "snapshot", "verify", fmt.Sprintf("--verify-files-percent=%d", pct), task.SnapshotID)
}

func (r Runner) restore(ctx context.Context, task Task, progress func(Progress)) error {
	return r.run(ctx, task, progress, "snapshot", "restore", task.SnapshotID, task.RestorePath)
}

func (r Runner) run(ctx context.Context, task Task, progress func(Progress), args ...string) error {
	return r.runCapture(ctx, task, progress, nil, args...)
}

func (r Runner) runCapture(ctx context.Context, task Task, progress func(Progress), stdout io.Writer, args ...string) error {
	base := []string{
		"--config-file", task.ConfigFile,
		"--no-persist-credentials",
		"--no-use-keyring",
		"--disable-file-logging",
		"--log-level=info",
	}
	cmd := exec.CommandContext(ctx, r.Bin, append(base, args...)...)
	cmd.Env = append(os.Environ(),
		"KOPIA_PASSWORD="+task.Password,
		"KOPIA_CHECK_FOR_UPDATES=false",
		"KOPIA_PERSIST_CREDENTIALS_ON_CONNECT=false",
	)
	if task.CacheDir != "" {
		cmd.Env = append(cmd.Env, "KOPIA_CACHE_DIRECTORY="+task.CacheDir)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if stdout != nil {
		cmd.Stdout = stdout
	} else {
		cmd.Stdout = &lineWriter{progress: progress, secret: task.Password}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	streamLines(stderr, func(line string) {
		line = Redact(line, task.Password)
		if progress == nil {
			return
		}
		p, _ := ParseProgressLine(line)
		p.Line = line
		progress(p)
	})
	err = cmd.Wait()
	if err != nil {
		return fmt.Errorf("kopia %s: %w", args[0], err)
	}
	return nil
}

type lineWriter struct {
	progress func(Progress)
	secret   string
	acc      []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.acc = append(w.acc, p...)
	w.drain(false)
	return len(p), nil
}

func (w *lineWriter) drain(final bool) {
	for {
		i := bytes.IndexAny(w.acc, "\r\n")
		if i < 0 {
			break
		}
		line := Redact(string(w.acc[:i]), w.secret)
		w.acc = w.acc[i+1:]
		if strings.TrimSpace(line) != "" && w.progress != nil {
			p, _ := ParseProgressLine(line)
			p.Line = line
			w.progress(p)
		}
	}
	if final && len(bytes.TrimSpace(w.acc)) > 0 && w.progress != nil {
		line := Redact(string(w.acc), w.secret)
		p, _ := ParseProgressLine(line)
		p.Line = line
		w.progress(p)
		w.acc = nil
	}
}

func streamLines(r io.Reader, fn func(string)) {
	buf := make([]byte, 4096)
	var acc []byte
	for {
		n, err := r.Read(buf)
		acc = append(acc, buf[:n]...)
		for {
			i := bytes.IndexAny(acc, "\r\n")
			if i < 0 {
				break
			}
			line := string(acc[:i])
			acc = acc[i+1:]
			if strings.TrimSpace(line) != "" {
				fn(line)
			}
		}
		if err != nil {
			break
		}
	}
	if strings.TrimSpace(string(acc)) != "" {
		fn(string(acc))
	}
}
