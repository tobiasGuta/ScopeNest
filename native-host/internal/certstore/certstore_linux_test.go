//go:build linux

package certstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFindNSSDBPrefersLegacyWhenPresent(t *testing.T) {
	home := t.TempDir()
	if _, err := findNSSDB(home); err == nil { t.Fatal("missing database accepted") }
	modern := filepath.Join(home, ".local", "share", "pki", "nssdb")
	legacy := filepath.Join(home, ".pki", "nssdb")
	for _, dir := range []string{modern, legacy} {
		if err := os.MkdirAll(dir, 0700); err != nil { t.Fatal(err) }
		if err := os.WriteFile(filepath.Join(dir, "cert9.db"), nil, 0600); err != nil { t.Fatal(err) }
		got, err := findNSSDB(home)
		if err != nil || got != dir { t.Fatalf("got %q, %v; want %q", got, err, dir) }
	}
}

func TestNSSListAndSSLTrust(t *testing.T) {
	rows, err := parseNSSList([]byte("\nCertificate Nickname                                         Trust Attributes\n                                                             SSL,S/MIME,JAR/XPI\n\nExternal CA                                                  CT,,\nNot SSL                                                      ,C,\n"))
	if err != nil || len(rows) != 2 || rows[0].name != "External CA" || !sslCA(rows[0].flags) || sslCA(rows[1].flags) { t.Fatalf("unexpected rows %#v, %v", rows, err) }
	if sslCA("pC,,") { t.Fatal("explicit distrust accepted") }
	if _, err := parseNSSList([]byte("bad output")); err == nil { t.Fatal("malformed output accepted") }
}

func TestLinuxNSSCertificateLifecycle(t *testing.T) {
	const tool = "/usr/bin/certutil"
	if _, err := os.Stat(tool); errors.Is(err, os.ErrNotExist) {
		if os.Getenv("CI") != "" { t.Fatal("CI requires certutil") }
		t.Skip("certutil is not installed")
	}
	db := nssDB{path: t.TempDir(), tool: tool}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := db.run(ctx, nil, "-N", "--empty-password"); err != nil { t.Fatal(err) }
	der, _ := generateTestCert(t, true)
	fp, err := FingerprintDER(der)
	if err != nil { t.Fatal(err) }
	nick, err := checkedNickname(der, fp)
	if err != nil { t.Fatal(err) }
	if _, err := checkedNickname(der, "WRONG"); !errors.Is(err, ErrFingerprintMismatch) { t.Fatal("fingerprint mismatch not rejected") }
	if ok, err := db.verify(ctx, der, nick); err != nil || ok { t.Fatalf("empty database: %v, %v", ok, err) }
	if existing, err := db.install(ctx, der, nick); err != nil || existing { t.Fatalf("install: %v, %v", existing, err) }
	if ok, err := db.verify(ctx, der, nick); err != nil || !ok { t.Fatalf("verify: %v, %v", ok, err) }
	if existing, err := db.install(ctx, der, nick); err != nil || !existing { t.Fatalf("repeat install: %v, %v", existing, err) }
	if err := db.remove(ctx, der, nick); err != nil { t.Fatal(err) }
	if ok, err := db.verify(ctx, der, nick); err != nil || ok { t.Fatalf("after removal: %v, %v", ok, err) }

	// An independently installed copy must not be modified or deleted.
	if _, err := db.run(ctx, der, "-A", "-n", "External CA", "-t", "C,,"); err != nil { t.Fatal(err) }
	if existing, err := db.install(ctx, der, nick); err != nil || !existing { t.Fatalf("external trust: %v, %v", existing, err) }
	if err := db.remove(ctx, der, nick); err == nil { t.Fatal("external removal should be refused") }
	if ok, err := db.verify(ctx, der, nick); err != nil || !ok { t.Fatalf("external trust lost: %v, %v", ok, err) }

	if _, err := db.run(ctx, nil, "-M", "-n", "External CA", "-t", ",,"); err != nil { t.Fatal(err) }
	if _, err := db.install(ctx, der, nick); err == nil { t.Fatal("external untrusted certificate was modified") }
	if ok, err := db.verify(ctx, der, nick); err != nil || ok { t.Fatalf("untrusted external CA: %v, %v", ok, err) }
}
