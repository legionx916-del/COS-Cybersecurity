// Package encryption provides real authenticated encryption (AES-256-GCM) for
// project data. The key comes from the KEY_GITHUB_PUSH secret and is never
// written to disk or logs.
package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// KeyEnvVar is the environment variable that holds the encryption secret.
const KeyEnvVar = "KEY_GITHUB_PUSH"

// ErrMissingKey is returned when the secret environment variable is not set.
var ErrMissingKey = fmt.Errorf("encryption: %s is not set", KeyEnvVar)

// ErrInvalidData is returned when ciphertext has a bad header or is too short.
var ErrInvalidData = errors.New("encryption: invalid or truncated ciphertext")

const (
	version   byte = 1
	nonceSize      = 12
	keySize        = 32
)

// loadKey reads the secret from the environment. A 32-byte key given as hex or
// base64 is used directly; any other secret is hashed to a 32-byte key.
func loadKey() ([]byte, error) {
	secret := strings.TrimSpace(os.Getenv(KeyEnvVar))
	if secret == "" {
		return nil, ErrMissingKey
	}
	if key, ok := decodeKey(secret); ok {
		return key, nil
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:], nil
}

func decodeKey(secret string) ([]byte, bool) {
	if key, err := hex.DecodeString(secret); err == nil && len(key) == keySize {
		return key, true
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if key, err := enc.DecodeString(secret); err == nil && len(key) == keySize {
			return key, true
		}
	}
	return nil, false
}

func newGCM() (cipher.AEAD, error) {
	key, err := loadKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("encryption: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("encryption: %w", err)
	}
	return aead, nil
}

// Encrypt seals plaintext with AES-256-GCM and a fresh random nonce.
// Output layout: version (1 byte) || nonce (12 bytes) || ciphertext+tag.
func Encrypt(plaintext []byte) ([]byte, error) {
	aead, err := newGCM()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("encryption: nonce: %w", err)
	}
	header := []byte{version}
	out := make([]byte, 0, len(header)+nonceSize+len(plaintext)+aead.Overhead())
	out = append(out, header...)
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, header)
	return out, nil
}

// Decrypt opens ciphertext produced by Encrypt. Wrong key or changed data fails.
func Decrypt(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) < 1+nonceSize || ciphertext[0] != version {
		return nil, ErrInvalidData
	}
	aead, err := newGCM()
	if err != nil {
		return nil, err
	}
	header := ciphertext[:1]
	nonce := ciphertext[1 : 1+nonceSize]
	plaintext, err := aead.Open(nil, nonce, ciphertext[1+nonceSize:], header)
	if err != nil {
		return nil, fmt.Errorf("encryption: decrypt: %w", err)
	}
	return plaintext, nil
}
