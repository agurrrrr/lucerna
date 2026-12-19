package git

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lucerna/internal/models"
)

func newTestCredentialsStore(t *testing.T) *CredentialsStore {
	t.Helper()
	dir := t.TempDir()
	key, err := loadOrCreateKey(filepath.Join(dir, "key.bin"))
	if err != nil {
		t.Fatalf("load test key: %v", err)
	}
	return &CredentialsStore{
		configPath: filepath.Join(dir, "credentials.json"),
		key:        key,
	}
}

func writeCredentialFile(t *testing.T, cs *CredentialsStore, url, password string) {
	t.Helper()
	creds := map[string]models.Credentials{
		normalizeURL(url): {RemoteURL: normalizeURL(url), Username: "user", Password: password},
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		t.Fatalf("marshal credentials: %v", err)
	}
	if err := os.WriteFile(cs.configPath, data, 0600); err != nil {
		t.Fatalf("write credentials file: %v", err)
	}
}

func readStoredPassword(t *testing.T, cs *CredentialsStore, url string) string {
	t.Helper()
	data, err := os.ReadFile(cs.configPath)
	if err != nil {
		t.Fatalf("read credentials file: %v", err)
	}
	var creds map[string]models.Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		t.Fatalf("unmarshal credentials: %v", err)
	}
	cred, ok := creds[normalizeURL(url)]
	if !ok {
		t.Fatalf("no credential stored for %s", url)
	}
	return cred.Password
}

func TestCredentialsRejectCorruptCiphertext(t *testing.T) {
	const url = "https://github.com/example/repo.git"

	t.Run("random bytes rejected", func(t *testing.T) {
		cs := newTestCredentialsStore(t)
		garbage := make([]byte, 32)
		if _, err := rand.Read(garbage); err != nil {
			t.Fatalf("read random: %v", err)
		}
		writeCredentialFile(t, cs, url, base64.StdEncoding.EncodeToString(garbage))

		if _, ok := cs.Get(url); ok {
			t.Fatalf("Get returned ok=true for corrupt ciphertext; password must not be usable garbage")
		}
	})

	t.Run("wrong key rejected", func(t *testing.T) {
		other := newTestCredentialsStore(t)
		encrypted, err := encryptWith(other.key, "s3cret")
		if err != nil {
			t.Fatalf("encrypt with other key: %v", err)
		}
		cs := newTestCredentialsStore(t)
		writeCredentialFile(t, cs, url, encrypted)

		if _, ok := cs.Get(url); ok {
			t.Fatalf("Get returned ok=true for ciphertext encrypted with a different key")
		}
	})

	t.Run("tampered ciphertext rejected", func(t *testing.T) {
		cs := newTestCredentialsStore(t)
		encrypted, err := encryptWith(cs.key, "s3cret")
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		raw, err := base64.StdEncoding.DecodeString(encrypted[len(encryptedPrefix):])
		if err != nil {
			t.Fatalf("decode stored ciphertext: %v", err)
		}
		raw[len(raw)-1] ^= 0xFF
		writeCredentialFile(t, cs, url, encryptedPrefix+base64.StdEncoding.EncodeToString(raw))

		if _, ok := cs.Get(url); ok {
			t.Fatalf("Get returned ok=true for tampered ciphertext")
		}
	})

	t.Run("legacy plaintext migrated on read", func(t *testing.T) {
		cs := newTestCredentialsStore(t)
		writeCredentialFile(t, cs, url, base64.StdEncoding.EncodeToString([]byte("legacy-secret")))

		cred, ok := cs.Get(url)
		if !ok {
			t.Fatalf("Get returned ok=false for legacy plaintext credential")
		}
		if cred.Password != "legacy-secret" {
			t.Fatalf("legacy password = %q, want legacy-secret", cred.Password)
		}
		if got := readStoredPassword(t, cs, url); got == base64.StdEncoding.EncodeToString([]byte("legacy-secret")) {
			t.Fatalf("legacy credential was not migrated to encrypted form")
		}

		cred2, ok := cs.Get(url)
		if !ok || cred2.Password != "legacy-secret" {
			t.Fatalf("migrated credential unreadable: ok=%v password=%q", ok, cred2.Password)
		}
	})
}

func TestKeyNotDerivedFromPublicValues(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key.bin")

	key, err := loadOrCreateKey(keyPath)
	if err != nil {
		t.Fatalf("loadOrCreateKey: %v", err)
	}
	if len(key) != keySize {
		t.Fatalf("key length = %d, want %d", len(key), keySize)
	}

	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("key file mode = %v, want 0600", info.Mode().Perm())
	}

	again, err := loadOrCreateKey(keyPath)
	if err != nil {
		t.Fatalf("reload key: %v", err)
	}
	if !bytes.Equal(key, again) {
		t.Fatalf("key changed between loads")
	}

	stored, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	if !bytes.Equal(key, stored) {
		t.Fatalf("key does not match key file contents")
	}

	for _, home := range []string{dir, "/home/someone", os.Getenv("HOME")} {
		if bytes.Equal(key, legacyDerivedKey(home)) {
			t.Fatalf("key equals sha256(%s|GOOS|GOARCH): derivable from public values", home)
		}
	}
}

func TestCiphertextNotDecryptableWithoutKeyFile(t *testing.T) {
	const url = "https://github.com/example/repo.git"
	const password = "s3cret"

	cs := newTestCredentialsStore(t)
	encrypted, err := encryptWith(cs.key, password)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	writeCredentialFile(t, cs, url, encrypted)

	// An attacker who knows the home path (and OS/arch) reproduces the old
	// derived key; the random key file is gone, so decryption must fail.
	attacker := &CredentialsStore{configPath: cs.configPath, key: legacyDerivedKey("/home/victim")}
	if _, err := decryptWith(attacker.key, encrypted); err == nil {
		t.Fatalf("attacker with legacy derived key decrypted the ciphertext")
	}
	if _, ok := attacker.Get(url); ok {
		t.Fatalf("attacker store Get returned ok=true without the key file")
	}

	if cred, ok := cs.Get(url); !ok || cred.Password != password {
		t.Fatalf("owner store could not read its own credential: ok=%v", ok)
	}
}

func TestNewStoreMigratesLegacyFile(t *testing.T) {
	const url = "https://github.com/example/repo.git"
	const password = "old-secret"

	home := t.TempDir()
	t.Setenv("HOME", home)

	configDir := filepath.Join(home, ".lucerna")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	legacyKey := legacyDerivedKey(home)
	encrypted, err := encryptWith(legacyKey, password)
	if err != nil {
		t.Fatalf("encrypt with legacy key: %v", err)
	}
	creds := map[string]models.Credentials{
		normalizeURL(url): {RemoteURL: normalizeURL(url), Username: "user", Password: encrypted},
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	configPath := filepath.Join(configDir, "credentials.json")
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}

	cs, err := NewCredentialsStore()
	if err != nil {
		t.Fatalf("NewCredentialsStore: %v", err)
	}

	cred, ok := cs.Get(url)
	if !ok || cred.Password != password {
		t.Fatalf("migrated credential unreadable: ok=%v password=%q", ok, cred.Password)
	}

	stored := readStoredPassword(t, cs, url)
	if stored == encrypted {
		t.Fatalf("credential still sealed with the legacy derived key")
	}
	if _, err := decryptWith(legacyKey, stored); err == nil {
		t.Fatalf("stored ciphertext still decryptable with the legacy derived key")
	}

	keyInfo, err := os.Stat(filepath.Join(configDir, "key.bin"))
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if keyInfo.Mode().Perm() != 0600 {
		t.Fatalf("key file mode = %v, want 0600", keyInfo.Mode().Perm())
	}
}

func TestMigrateLegacyDerivedKeyEntries(t *testing.T) {
	const url = "https://github.com/example/repo.git"
	const password = "old-secret"

	cs := newTestCredentialsStore(t)
	legacyKey := legacyDerivedKey("/home/someone")
	encrypted, err := encryptWith(legacyKey, password)
	if err != nil {
		t.Fatalf("encrypt with legacy key: %v", err)
	}
	writeCredentialFile(t, cs, url, encrypted)

	if err := cs.migrateLegacyKeys(legacyKey); err != nil {
		t.Fatalf("migrateLegacyKeys: %v", err)
	}

	cred, ok := cs.Get(url)
	if !ok || cred.Password != password {
		t.Fatalf("migrated credential unreadable: ok=%v password=%q", ok, cred.Password)
	}

	stored := readStoredPassword(t, cs, url)
	if stored == encrypted {
		t.Fatalf("credential still sealed with the legacy derived key")
	}
	if _, err := decryptWith(legacyKey, stored); err == nil {
		t.Fatalf("stored ciphertext still decryptable with the legacy derived key")
	}

	if err := cs.migrateLegacyKeys(legacyKey); err != nil {
		t.Fatalf("second migrateLegacyKeys: %v", err)
	}
	if got := readStoredPassword(t, cs, url); got != stored {
		t.Fatalf("second migration changed the stored ciphertext")
	}
}
