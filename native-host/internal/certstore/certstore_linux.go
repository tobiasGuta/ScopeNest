//go:build linux

package certstore

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// LinuxTrustStore manages the desktop user's shared Chromium NSS SQL DB.
// It deliberately does not change Fedora's system trust store or browser flags.
type LinuxTrustStore struct{}

func NewTrustStore() TrustStore { return LinuxTrustStore{} }
func (LinuxTrustStore) Scope() string { return "linux-user-nss-shared" }
// Report capability even if certutil or the DB is missing, so a missing
// dependency cannot silently downgrade launch checks to manual acknowledgment.
func (LinuxTrustStore) Supported() bool { return true }

type nssDB struct {
	path string
	tool string
}

func findNSSDB(home string) (string, error) {
	if !filepath.IsAbs(home) {
		return "", errors.New("cannot determine an absolute user home directory")
	}
	// Chromium M146+ prefers the legacy location if a DB already exists there.
	for _, dir := range []string{filepath.Join(home, ".pki", "nssdb"), filepath.Join(home, ".local", "share", "pki", "nssdb")} {
		info, err := os.Stat(filepath.Join(dir, "cert9.db"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("cannot access the Chromium NSS certificate database")
		}
		return dir, nil
	}
	// Do not guess a path for older Chromium builds or create a new shared DB
	// during a read-only check. A normal Chromium launch initializes its DB.
	return "", errors.New("Chromium NSS database not found; launch the intended desktop browser once without the proxy")
}

func openNSS() (nssDB, error) {
	if os.Geteuid() == 0 {
		return nssDB{}, errors.New("run ScopeNest as your desktop user, not root")
	}
	home, err := os.UserHomeDir()
	if err != nil { return nssDB{}, err }
	path, err := findNSSDB(home)
	if err != nil { return nssDB{}, err }
	// Use the distro-installed binary, not a PATH supplied by an agent or browser.
	const tool = "/usr/bin/certutil"
	if info, err := os.Stat(tool); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return nssDB{}, errors.New("NSS certutil is missing; install nss-tools on Fedora or libnss3-tools on Debian/Ubuntu")
	}
	return nssDB{path: path, tool: tool}, nil
}

func (db nssDB) run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, db.tool, append([]string{"-d", "sql:" + db.path}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if ctx.Err() != nil { return nil, errors.New("NSS certificate operation timed out") }
	if err != nil { return nil, fmt.Errorf("NSS certificate operation %s failed: %w", args[0], err) }
	return out, nil
}

type nssEntry struct { name, flags string }
var nssListRow = regexp.MustCompile(`^(.+?)[ \t]+([A-Za-z]*,[A-Za-z]*,[A-Za-z]*)[ \t]*$`)

func parseNSSList(out []byte) ([]nssEntry, error) {
	var result []nssEntry
	names := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSuffix(line, "\r")
		trim := strings.TrimSpace(line)
		if trim == "" || trim == "Certificate Nickname                                         Trust Attributes" || trim == "SSL,S/MIME,JAR/XPI" { continue }
		match := nssListRow.FindStringSubmatch(line)
		if match == nil { return nil, errors.New("unexpected NSS certificate listing") }
		name := strings.TrimSpace(match[1])
		if name == "" || names[name] { return nil, errors.New("ambiguous NSS certificate nickname") }
		names[name] = true
		result = append(result, nssEntry{name, match[2]})
	}
	return result, nil
}

func sslCA(flags string) bool {
	ssl := strings.Split(flags, ",")[0]
	return strings.Contains(ssl, "C") && !strings.Contains(ssl, "p")
}

func checkedNickname(der []byte, fingerprint string) (string, error) {
	actual, err := FingerprintDER(der)
	if err != nil { return "", err }
	if actual != fingerprint { return "", ErrFingerprintMismatch }
	cert, err := x509.ParseCertificate(der)
	if err != nil { return "", err }
	if !cert.IsCA { return "", ErrNotCA }
	return "ScopeNest SHA256 " + strings.ReplaceAll(actual, ":", ""), nil
}

// Inspect every existing nickname so pre-existing trust is never claimed as
// ScopeNest-owned and an existing untrusted entry is never silently modified.
func (db nssDB) inspect(ctx context.Context, der []byte, nickname string) (matches []nssEntry, err error) {
	out, err := db.run(ctx, nil, "-L")
	if err != nil { return nil, err }
	entries, err := parseNSSList(out)
	if err != nil { return nil, err }
	for _, entry := range entries {
		raw, err := db.run(ctx, nil, "-L", "-n", entry.name, "-r")
		if err != nil { return nil, err }
		if entry.name == nickname && !bytes.Equal(raw, der) {
			return nil, errors.New("ScopeNest NSS nickname collision; refusing to modify trust")
		}
		if bytes.Equal(raw, der) { matches = append(matches, entry) }
	}
	return matches, nil
}

func (db nssDB) verify(ctx context.Context, der []byte, nickname string) (bool, error) {
	entries, err := db.inspect(ctx, der, nickname)
	if err != nil { return false, err }
	for _, entry := range entries {
		if sslCA(entry.flags) { return true, nil }
	}
	return false, nil
}

func (db nssDB) install(ctx context.Context, der []byte, nickname string) (bool, error) {
	entries, err := db.inspect(ctx, der, nickname)
	if err != nil { return false, err }
	for _, entry := range entries {
		if sslCA(entry.flags) { return true, nil }
	}
	if len(entries) != 0 {
		return false, errors.New("certificate already exists without SSL CA trust; review it in Chrome before granting trust")
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil { return false, err }
	now := time.Now()
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return false, errors.New("CA certificate is not currently valid")
	}
	if _, err := db.run(ctx, der, "-A", "-n", nickname, "-t", "C,,"); err != nil { return false, err }
	entries, err = db.inspect(ctx, der, nickname)
	if err != nil { return false, err }
	for _, entry := range entries {
		if entry.name == nickname && entry.flags == "C,," { return false, nil }
	}
	return false, errors.New("installed NSS CA could not be verified")
}

func (db nssDB) remove(ctx context.Context, der []byte, nickname string) error {
	entries, err := db.inspect(ctx, der, nickname)
	if err != nil { return err }
	for _, entry := range entries {
		if entry.name != nickname {
			// Do not remove any alias owned by an external application.
			if sslCA(entry.flags) { return errors.New("external NSS trust exists; refusing removal") }
			continue
		}
		if entry.flags != "C,," { return errors.New("NSS trust attributes changed externally; refusing removal") }
	}
	for _, entry := range entries {
		if entry.name == nickname {
			_, err := db.run(ctx, nil, "-D", "-n", nickname)
			return err
		}
	}
	return nil
}

func (LinuxTrustStore) Verify(der []byte, fingerprint string) (bool, error) {
	nick, err := checkedNickname(der, fingerprint)
	if err != nil { return false, err }
	db, err := openNSS()
	if err != nil { return false, err }
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return db.verify(ctx, der, nick)
}
func (LinuxTrustStore) Install(der []byte, fingerprint string) (bool, error) {
	nick, err := checkedNickname(der, fingerprint)
	if err != nil { return false, err }
	db, err := openNSS()
	if err != nil { return false, err }
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return db.install(ctx, der, nick)
}
func (LinuxTrustStore) Remove(der []byte, fingerprint string) error {
	nick, err := checkedNickname(der, fingerprint)
	if err != nil { return err }
	db, err := openNSS()
	if err != nil { return err }
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return db.remove(ctx, der, nick)
}
