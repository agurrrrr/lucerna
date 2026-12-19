package git

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"lucerna/internal/models"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

// encryptedPrefix marks passwords stored in AES-GCM form. Values without it
// are legacy base64 plaintext, which is migrated to the encrypted form on read.
const encryptedPrefix = "enc:"

const (
	keyFileName = "key.bin"
	keySize     = 32
)

// CredentialsStore manages credentials storage
type CredentialsStore struct {
	configPath string
	key        []byte
}

// NewCredentialsStore creates a new credentials store
func NewCredentialsStore() (*CredentialsStore, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	configDir := filepath.Join(home, ".lucerna")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return nil, err
	}

	// The key is random bytes in a 0600 file next to the credentials, not
	// derivable from public values (home path, OS, arch), so a leaked
	// credentials.json alone cannot be decrypted.
	key, err := loadOrCreateKey(filepath.Join(configDir, keyFileName))
	if err != nil {
		return nil, err
	}

	cs := &CredentialsStore{
		configPath: filepath.Join(configDir, "credentials.json"),
		key:        key,
	}

	if err := cs.migrateLegacyKeys(legacyDerivedKey(home)); err != nil {
		return nil, err
	}

	return cs, nil
}

// loadOrCreateKey reads the key file, creating it with random bytes when absent.
// Written via temp file + rename so a crash can never leave a partial key.
func loadOrCreateKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err == nil {
		if len(key) != keySize {
			return nil, fmt.Errorf("key file %s: unexpected length %d", path, len(key))
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}

	key = make([]byte, keySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), keyFileName+".tmp-*")
	if err != nil {
		return nil, err
	}
	if _, err := tmp.Write(key); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return key, nil
}

// legacyDerivedKey is the key older versions derived from public values
// (sha256 of home|GOOS|GOARCH). It exists only to decrypt credentials saved
// before the upgrade; nothing new is encrypted with it.
func legacyDerivedKey(home string) []byte {
	seed := home + "|" + runtime.GOOS + "|" + runtime.GOARCH
	hash := sha256.Sum256([]byte(seed))
	return hash[:]
}

// migrateLegacyKeys re-encrypts entries still sealed with the old derived key
// using the current key. Entries that neither key can decrypt are left alone.
func (cs *CredentialsStore) migrateLegacyKeys(legacyKey []byte) error {
	credentials, err := cs.loadAll()
	if err != nil {
		return err
	}

	migrated := false
	for remote, cred := range credentials {
		if !strings.HasPrefix(cred.Password, encryptedPrefix) {
			continue
		}
		if _, err := decryptWith(cs.key, cred.Password); err == nil {
			continue
		}
		plain, err := decryptWith(legacyKey, cred.Password)
		if err != nil {
			continue
		}
		encrypted, err := encryptWith(cs.key, plain)
		if err != nil {
			return err
		}
		cred.Password = encrypted
		credentials[remote] = cred
		migrated = true
	}

	if migrated {
		return cs.saveAll(credentials)
	}
	return nil
}

// encryptWith encrypts a password using AES-GCM with the given key
func encryptWith(key []byte, password string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(password), nil)
	return encryptedPrefix + base64.StdEncoding.EncodeToString(ciphertext), nil
}

// decryptWith decrypts an AES-GCM encrypted password with the given key. Only
// values with the encryptedPrefix are decrypted; anything else is rejected so
// that corrupted or tampered ciphertext can never be mistaken for a password.
func decryptWith(key []byte, encrypted string) (string, error) {
	if !strings.HasPrefix(encrypted, encryptedPrefix) {
		return "", fmt.Errorf("credential is not in encrypted form")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encrypted, encryptedPrefix))
	if err != nil {
		return "", fmt.Errorf("failed to decode: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt: %w", err)
	}

	return string(plaintext), nil
}

// decodeLegacyPassword decodes a legacy base64 plaintext password. The decoded
// bytes must be valid UTF-8 printable text: random bytes from corrupted or
// tampered data are rejected instead of being handed back as a password.
// (Invalid UTF-8 decodes to U+FFFD, which counts as printable, so validity is
// checked explicitly.)
func decodeLegacyPassword(stored string) (string, bool) {
	decoded, err := base64.StdEncoding.DecodeString(stored)
	if err != nil || len(decoded) == 0 || !utf8.Valid(decoded) {
		return "", false
	}
	for _, r := range string(decoded) {
		if !unicode.IsPrint(r) {
			return "", false
		}
	}
	return string(decoded), true
}

// normalizeURL extracts the host from a URL for matching
func normalizeURL(remoteURL string) string {
	// Parse the URL
	u, err := url.Parse(remoteURL)
	if err != nil {
		// Try to handle git@ style URLs
		if strings.HasPrefix(remoteURL, "git@") {
			// git@github.com:user/repo.git -> github.com/user/repo
			parts := strings.SplitN(remoteURL, ":", 2)
			if len(parts) == 2 {
				host := strings.TrimPrefix(parts[0], "git@")
				path := strings.TrimSuffix(parts[1], ".git")
				return host + "/" + path
			}
		}
		return remoteURL
	}

	// Remove .git suffix
	path := strings.TrimSuffix(u.Path, ".git")
	return u.Host + path
}

// Save saves credentials for a remote URL
func (cs *CredentialsStore) Save(remoteURL, username, password string) error {
	credentials, err := cs.loadAll()
	if err != nil {
		credentials = make(map[string]models.Credentials)
	}

	encryptedPassword, err := encryptWith(cs.key, password)
	if err != nil {
		return fmt.Errorf("failed to encrypt password: %w", err)
	}

	normalizedURL := normalizeURL(remoteURL)
	credentials[normalizedURL] = models.Credentials{
		RemoteURL: normalizedURL,
		Username:  username,
		Password:  encryptedPassword,
	}

	return cs.saveAll(credentials)
}

// Get retrieves credentials for a remote URL
func (cs *CredentialsStore) Get(remoteURL string) (*models.Credentials, bool) {
	credentials, err := cs.loadAll()
	if err != nil {
		return nil, false
	}

	normalizedURL := normalizeURL(remoteURL)
	cred, exists := credentials[normalizedURL]
	if !exists {
		return nil, false
	}

	decrypted, err := decryptWith(cs.key, cred.Password)
	if err != nil {
		legacy, isLegacy := decodeLegacyPassword(cred.Password)
		if !isLegacy {
			return nil, false
		}
		encrypted, encErr := encryptWith(cs.key, legacy)
		if encErr != nil {
			return nil, false
		}
		credentials[normalizedURL] = models.Credentials{
			RemoteURL: normalizedURL,
			Username:  cred.Username,
			Password:  encrypted,
		}
		if saveErr := cs.saveAll(credentials); saveErr != nil {
			return nil, false
		}
		cred.Password = legacy
		return &cred, true
	}
	cred.Password = decrypted
	return &cred, true
}

// Delete removes credentials for a remote URL
func (cs *CredentialsStore) Delete(remoteURL string) error {
	credentials, err := cs.loadAll()
	if err != nil {
		return nil
	}

	normalizedURL := normalizeURL(remoteURL)
	delete(credentials, normalizedURL)

	return cs.saveAll(credentials)
}

// loadAll loads all credentials from file
func (cs *CredentialsStore) loadAll() (map[string]models.Credentials, error) {
	data, err := os.ReadFile(cs.configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]models.Credentials), nil
		}
		return nil, err
	}

	var credentials map[string]models.Credentials
	if err := json.Unmarshal(data, &credentials); err != nil {
		return make(map[string]models.Credentials), nil
	}

	return credentials, nil
}

// saveAll saves all credentials to file
func (cs *CredentialsStore) saveAll(credentials map[string]models.Credentials) error {
	data, err := json.MarshalIndent(credentials, "", "  ")
	if err != nil {
		return err
	}

	// Use restrictive permissions for credentials file
	return os.WriteFile(cs.configPath, data, 0600)
}
