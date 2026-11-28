// Package selfbackup writes and restores an age-encrypted controller bundle.
package selfbackup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/a5c/order/internal/config"
	"github.com/a5c/order/internal/storage"
)

const (
	Format         = "order-self-backup-v1"
	maxBundleBytes = 512 << 20
	maxFiles       = 16
)

// ErrTargetNotEmpty is returned when restore is pointed at a directory that already has files.
var ErrTargetNotEmpty = errors.New("restore target is not empty")

// Manifest is the SHA-256 index stored inside the encrypted bundle.
type Manifest struct {
	Format    string     `json:"format"`
	CreatedAt time.Time  `json:"created_at"`
	Version   string     `json:"order_version"`
	Files     []FileHash `json:"files"`
}

// FileHash is one bundled file.
type FileHash struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Result is returned after a successful self-backup.
type Result struct {
	Path     string   `json:"path"`
	Manifest Manifest `json:"manifest"`
}

var bundleNames = map[string]bool{
	"sqlite.db":     true,
	"config.json":   true,
	"identity.txt":  true,
	"vault.age":     true,
	"manifest.json": true,
}

// Create writes an age-encrypted bundle. The SQLite file is an online backup, not a raw copy.
func Create(ctx context.Context, st *storage.Store, dataDir, output, passphrase, version string, workFactor int) (Result, error) {
	if st == nil {
		return Result{}, errors.New("store is required")
	}
	if err := checkPassphrase(passphrase); err != nil {
		return Result{}, err
	}
	if output == "" {
		return Result{}, errors.New("output path is required")
	}
	outAbs, err := filepath.Abs(output)
	if err != nil {
		return Result{}, err
	}
	if _, err := os.Stat(outAbs); err == nil {
		return Result{}, fmt.Errorf("output already exists: %s", outAbs)
	}
	tmp, err := os.MkdirTemp("", "order-self-backup-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)
	snap := filepath.Join(tmp, "sqlite.db")
	if err := st.OnlineBackup(ctx, snap); err != nil {
		return Result{}, err
	}
	files := map[string][]byte{}
	b, err := os.ReadFile(snap)
	if err != nil {
		return Result{}, err
	}
	files["sqlite.db"] = b
	cfgBytes, err := configBytes(dataDir)
	if err != nil {
		return Result{}, err
	}
	files["config.json"] = cfgBytes
	for _, name := range []string{"identity.txt", "vault.age"} {
		p := filepath.Join(dataDir, name)
		body, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Result{}, err
		}
		files[name] = body
	}
	man := Manifest{Format: Format, CreatedAt: time.Now().UTC(), Version: version}
	for _, name := range []string{"sqlite.db", "config.json", "identity.txt", "vault.age"} {
		body, ok := files[name]
		if !ok {
			continue
		}
		sum := sha256.Sum256(body)
		man.Files = append(man.Files, FileHash{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))})
	}
	manBytes, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return Result{}, err
	}
	files["manifest.json"] = manBytes
	zipBytes, err := zipFiles(files)
	if err != nil {
		return Result{}, err
	}
	if err := encryptFile(outAbs, zipBytes, passphrase, workFactor); err != nil {
		return Result{}, err
	}
	return Result{Path: outAbs, Manifest: man}, nil
}

// Verify decrypts a bundle and checks the manifest and SQLite integrity.
func Verify(bundlePath, passphrase string) (Manifest, error) {
	files, err := openBundle(bundlePath, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	return checkFiles(files)
}

// Restore decrypts a bundle into an empty directory and rewrites config data_dir.
func Restore(bundlePath, passphrase, target string) (Manifest, error) {
	files, err := openBundle(bundlePath, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	man, err := checkFiles(files)
	if err != nil {
		return Manifest{}, err
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return Manifest{}, err
	}
	if err := ensureEmpty(abs); err != nil {
		return Manifest{}, err
	}
	var cfg config.Config
	if err := json.Unmarshal(files["config.json"], &cfg); err != nil {
		return Manifest{}, fmt.Errorf("config.json: %w", err)
	}
	cfg.DataDir = abs
	if cfg.Listen == "" {
		cfg.Listen = config.DefaultListen
	}
	if cfg.ControllerName == "" {
		cfg.ControllerName = "primary"
	}
	rewritten, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	rewritten = append(rewritten, '\n')
	writes := map[string][]byte{
		"order.db":    files["sqlite.db"],
		"config.json": rewritten,
	}
	if b, ok := files["identity.txt"]; ok {
		writes["identity.txt"] = b
	}
	if b, ok := files["vault.age"]; ok {
		writes["vault.age"] = b
	}
	for name, body := range writes {
		mode := os.FileMode(0o600)
		if name == "config.json" {
			mode = 0o600
		}
		if err := os.WriteFile(filepath.Join(abs, name), body, mode); err != nil {
			return Manifest{}, err
		}
	}
	return man, nil
}

func configBytes(dataDir string) ([]byte, error) {
	cfg, ok, err := config.Load(dataDir)
	if err != nil {
		return nil, err
	}
	if !ok {
		cfg = config.Config{DataDir: dataDir, Listen: config.DefaultListen, TLS: true, ControllerName: "primary"}
	}
	if cfg.DataDir == "" {
		cfg.DataDir = dataDir
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func checkPassphrase(p string) error {
	if len(p) < 12 {
		return errors.New("backup passphrase must be at least 12 characters")
	}
	return nil
}

func zipFiles(files map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	order := []string{"sqlite.db", "config.json", "identity.txt", "vault.age", "manifest.json"}
	for _, name := range order {
		body, ok := files[name]
		if !ok {
			continue
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encryptFile(path string, plaintext []byte, passphrase string, workFactor int) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	rec, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return err
	}
	if workFactor > 0 {
		rec.SetWorkFactor(workFactor)
	}
	w, err := age.Encrypt(f, rec)
	if err != nil {
		return err
	}
	if _, err := w.Write(plaintext); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

func openBundle(path, passphrase string) (map[string][]byte, error) {
	if err := checkPassphrase(passphrase); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ident, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(f, ident)
	if err != nil {
		return nil, fmt.Errorf("decrypt bundle: %w", err)
	}
	plain, err := io.ReadAll(io.LimitReader(r, maxBundleBytes+1))
	if err != nil {
		return nil, err
	}
	if len(plain) > maxBundleBytes {
		return nil, errors.New("bundle exceeds size limit")
	}
	zr, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		return nil, fmt.Errorf("bundle zip: %w", err)
	}
	if len(zr.File) == 0 || len(zr.File) > maxFiles {
		return nil, errors.New("bundle has an unexpected file count")
	}
	out := map[string][]byte{}
	var total int64
	for _, zf := range zr.File {
		name, err := safeName(zf.Name)
		if err != nil {
			return nil, err
		}
		if !bundleNames[name] {
			return nil, fmt.Errorf("unexpected file %s", name)
		}
		if zf.UncompressedSize64 > maxBundleBytes {
			return nil, errors.New("bundled file exceeds size limit")
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(rc, maxBundleBytes+1))
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		total += int64(len(body))
		if total > maxBundleBytes {
			return nil, errors.New("bundle exceeds size limit")
		}
		out[name] = body
	}
	return out, nil
}

func safeName(name string) (string, error) {
	if name != filepath.Base(name) || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("illegal bundle path %q", name)
	}
	return name, nil
}

func checkFiles(files map[string][]byte) (Manifest, error) {
	raw, ok := files["manifest.json"]
	if !ok {
		return Manifest{}, errors.New("manifest.json missing")
	}
	if _, ok := files["sqlite.db"]; !ok {
		return Manifest{}, errors.New("sqlite.db missing")
	}
	var man Manifest
	if err := json.Unmarshal(raw, &man); err != nil {
		return Manifest{}, fmt.Errorf("manifest: %w", err)
	}
	if man.Format != Format {
		return Manifest{}, fmt.Errorf("unknown bundle format %q", man.Format)
	}
	seen := map[string]bool{}
	for _, fh := range man.Files {
		body, ok := files[fh.Name]
		if !ok {
			return Manifest{}, fmt.Errorf("manifest lists missing file %s", fh.Name)
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != fh.SHA256 || int64(len(body)) != fh.Size {
			return Manifest{}, fmt.Errorf("checksum mismatch for %s", fh.Name)
		}
		seen[fh.Name] = true
	}
	for name := range files {
		if name == "manifest.json" {
			continue
		}
		if !seen[name] {
			return Manifest{}, fmt.Errorf("file %s is not in the manifest", name)
		}
	}
	tmp, err := os.CreateTemp("", "order-snap-*.db")
	if err != nil {
		return Manifest{}, err
	}
	snap := tmp.Name()
	defer os.Remove(snap)
	if _, err := tmp.Write(files["sqlite.db"]); err != nil {
		_ = tmp.Close()
		return Manifest{}, err
	}
	if err := tmp.Close(); err != nil {
		return Manifest{}, err
	}
	if err := storage.VerifySnapshotFile(context.Background(), snap); err != nil {
		return Manifest{}, err
	}
	return man, nil
}

func ensureEmpty(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(path, 0o700)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrTargetNotEmpty, path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%w: %s", ErrTargetNotEmpty, path)
	}
	return nil
}
