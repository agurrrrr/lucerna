package git

import (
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
	return &CredentialsStore{
		configPath: filepath.Join(dir, "credentials.json"),
		key:        deriveKey(dir),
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
		other := &CredentialsStore{configPath: cs_dummy(t), key: deriveKey("other-machine")}
		encrypted, err := other.encryptPassword("s3cret")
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
		encrypted, err := cs.encryptPassword("s3cret")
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

func cs_dummy(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "unused.json")
}
