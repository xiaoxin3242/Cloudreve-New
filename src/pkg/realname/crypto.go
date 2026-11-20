package realname

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrNoSecret reports a missing site encryption secret. Callers must surface it
// as a configuration problem instead of a generic internal error: without it no
// verification can ever be submitted, and the cause is invisible in release
// builds otherwise.
var ErrNoSecret = errors.New("realname: empty encryption secret")

// Encrypt seals plaintext with AES-256-GCM. The key is derived from the
// supplied secret via SHA-256, and the random nonce is prepended to the
// ciphertext before base64 encoding.
func Encrypt(secret, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if secret == "" {
		return "", ErrNoSecret
	}

	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", fmt.Errorf("realname: init cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("realname: init gcm: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("realname: generate nonce: %w", err)
	}

	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value produced by Encrypt.
func Decrypt(secret, encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}

	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("realname: decode ciphertext: %w", err)
	}

	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", fmt.Errorf("realname: init cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("realname: init gcm: %w", err)
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("realname: ciphertext too short")
	}

	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("realname: decrypt: %w", err)
	}
	return string(plain), nil
}

// MaskName keeps the first character and masks the rest.
func MaskName(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) == 0 {
		return ""
	}
	if len(runes) == 1 {
		return "*"
	}
	return string(runes[0]) + strings.Repeat("*", len(runes)-1)
}

// MaskIDCard keeps the first 6 and last 4 characters.
func MaskIDCard(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= 10 {
		if len(id) <= 4 {
			return strings.Repeat("*", len(id))
		}
		return id[:2] + strings.Repeat("*", len(id)-4) + id[len(id)-2:]
	}
	return id[:6] + strings.Repeat("*", len(id)-10) + id[len(id)-4:]
}
