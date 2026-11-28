// Package secrets is an age-encrypted map addressed as secret://name.
package secrets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"filippo.io/age"
)

const (
	identityName = "identity.txt"
	vaultName    = "vault.age"
)

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Vault holds an X25519 identity and an encrypted JSON object.
type Vault struct {
	dir      string
	identity *age.X25519Identity
}

// Open loads or creates the vault in dir.
func Open(dir string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	idPath := filepath.Join(dir, identityName)
	ident, err := loadOrCreateIdentity(idPath)
	if err != nil {
		return nil, err
	}
	v := &Vault{dir: dir, identity: ident}
	if _, err := os.Stat(v.file()); errors.Is(err, os.ErrNotExist) {
		if err := v.write(map[string]string{}); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if _, err := v.read(); err != nil {
		return nil, err
	}
	return v, nil
}

// Dir is the vault directory.
func (v *Vault) Dir() string { return v.dir }

// IdentityPath is the age identity file included in a self-backup.
func (v *Vault) IdentityPath() string { return filepath.Join(v.dir, identityName) }

// FilePath is the encrypted vault included in a self-backup.
func (v *Vault) FilePath() string { return v.file() }

func (v *Vault) file() string { return filepath.Join(v.dir, vaultName) }

// Set stores one secret. The value is not written to the change log by callers.
func (v *Vault) Set(name, value string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("secret name %q is invalid", name)
	}
	if value == "" {
		return errors.New("secret value is empty")
	}
	m, err := v.read()
	if err != nil {
		return err
	}
	m[name] = value
	return v.write(m)
}

// Get returns a secret value.
func (v *Vault) Get(name string) (string, bool, error) {
	m, err := v.read()
	if err != nil {
		return "", false, err
	}
	val, ok := m[name]
	return val, ok, nil
}

// Names lists secret names, never values.
func (v *Vault) Names() ([]string, error) {
	m, err := v.read()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortStrings(out)
	return out, nil
}

// Resolve expands secret://name. Other strings are returned unchanged.
func (v *Vault) Resolve(ref string) (string, error) {
	const p = "secret://"
	if !strings.HasPrefix(ref, p) {
		return ref, nil
	}
	name := strings.TrimPrefix(ref, p)
	val, ok, err := v.Get(name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("secret %s not found", ref)
	}
	return val, nil
}

func (v *Vault) read() (map[string]string, error) {
	f, err := os.Open(v.file())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := age.Decrypt(f, v.identity)
	if err != nil {
		return nil, fmt.Errorf("decrypt vault: %w", err)
	}
	var m map[string]string
	if err := json.NewDecoder(r).Decode(&m); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("decode vault: %w", err)
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

func (v *Vault) write(m map[string]string) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, v.identity.Recipient())
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return writeAtomic(v.file(), buf.Bytes(), 0o600)
}

func loadOrCreateIdentity(path string) (*age.X25519Identity, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		ident, err := age.GenerateX25519Identity()
		if err != nil {
			return nil, err
		}
		text := "# Order age identity. Keep this file secret.\n# public key: " + ident.Recipient().String() + "\n" + ident.String() + "\n"
		if err := writeAtomic(path, []byte(text), 0o600); err != nil {
			return nil, err
		}
		return ident, nil
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return age.ParseX25519Identity(line)
	}
	return nil, errors.New("identity file has no key")
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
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
	return os.Rename(name, path)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		j := i
		for j > 0 && s[j] < s[j-1] {
			s[j], s[j-1] = s[j-1], s[j]
			j--
		}
	}
}
