// Package secretbox encrypts small secrets (an API key) for storage in the database.
//
// AES-256-GCM with a key that never lives in the database: QUESTS_SECRET_KEY
// (32 bytes, base64) when set, else a random key generated once into
// <data dir>/secret.key (0600). A database dump on its own therefore reveals
// nothing; losing the key loses the secrets (they are re-entered, not recovered).
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	prefixV1 = "v1:"
	prefixV2 = "v2:"
)

// ErrBadKey is returned when the stored value cannot be opened with the current key.
var ErrBadKey = errors.New("секрет нельзя расшифровать текущим ключом (QUESTS_SECRET_KEY / data/secret.key изменился?)")

// Box seals and opens strings.
type Box struct {
	aead      cipher.AEAD
	fallbacks []cipher.AEAD
}

// New builds a Box from a 32-byte key.
func New(key []byte) (*Box, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secretbox: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// WithFallbacks returns a copy of b that also tries old keys when opening.
func (b *Box) WithFallbacks(old ...*Box) *Box {
	if b == nil {
		return nil
	}
	out := &Box{aead: b.aead, fallbacks: append([]cipher.AEAD(nil), b.fallbacks...)}
	for _, o := range old {
		if o != nil && o.aead != nil {
			out.fallbacks = append(out.fallbacks, o.aead)
		}
	}
	return out
}

// Load returns the Box for this installation (see the package comment).
// Optional QUESTS_SECRET_OLD_KEYS (comma-separated base64 32-byte keys) are
// attached as read fallbacks for zero-downtime key rotation.
func Load(dataDir string) (*Box, error) {
	box, err := loadPrimary(dataDir)
	if err != nil {
		return nil, err
	}
	if rawOld := strings.TrimSpace(os.Getenv("QUESTS_SECRET_OLD_KEYS")); rawOld != "" {
		for _, part := range strings.Split(rawOld, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			key, derr := base64.StdEncoding.DecodeString(part)
			if derr != nil {
				return nil, fmt.Errorf("QUESTS_SECRET_OLD_KEYS contains invalid base64: %w", derr)
			}
			fb, nerr := New(key)
			if nerr != nil {
				return nil, fmt.Errorf("QUESTS_SECRET_OLD_KEYS: %w", nerr)
			}
			box.fallbacks = append(box.fallbacks, fb.aead)
		}
	}
	return box, nil
}

func loadPrimary(dataDir string) (*Box, error) {
	if raw := strings.TrimSpace(os.Getenv("QUESTS_SECRET_KEY")); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("QUESTS_SECRET_KEY is not base64: %w", err)
		}
		return New(key)
	}
	path := filepath.Join(dataDir, "secret.key")
	if raw, err := os.ReadFile(path); err == nil {
		key, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if derr != nil {
			return nil, fmt.Errorf("%s is not base64: %w", path, derr)
		}
		return New(key)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
		return nil, err
	}
	return New(key)
}

// Seal encrypts s in legacy v1 format (without AAD).
func (b *Box) Seal(s string) (string, error) {
	return b.sealWith(prefixV1, s, nil)
}

// SealAAD encrypts s in v2 format bound to additional authenticated data.
func (b *Box) SealAAD(s string, aad []byte) (string, error) {
	return b.sealWith(prefixV2, s, aad)
}

func (b *Box) sealWith(pfx, s string, aad []byte) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead.Seal(nonce, nonce, []byte(s), aad)
	return pfx + base64.StdEncoding.EncodeToString(out), nil
}

// Open reverses Seal (v1 without AAD).
func (b *Box) Open(sealed string) (string, error) {
	return b.OpenAAD(sealed, nil)
}

// OpenAAD reverses SealAAD (v2 with AAD) and also accepts legacy v1 values (without AAD).
func (b *Box) OpenAAD(sealed string, aad []byte) (string, error) {
	if raw, ok := strings.CutPrefix(sealed, prefixV2); ok {
		return b.openRaw(raw, aad)
	}
	if raw, ok := strings.CutPrefix(sealed, prefixV1); ok {
		return b.openRaw(raw, nil)
	}
	return "", ErrBadKey
}

// IsSealed reports whether s carries a known secretbox format prefix.
func IsSealed(s string) bool {
	return strings.HasPrefix(s, prefixV2) || strings.HasPrefix(s, prefixV1)
}

// IsCurrentAAD reports whether sealed is in v2 format and opens with the primary key and aad.
func (b *Box) IsCurrentAAD(sealed string, aad []byte) bool {
	raw, ok := strings.CutPrefix(sealed, prefixV2)
	if !ok {
		return false
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(data) < b.aead.NonceSize() {
		return false
	}
	_, err = b.aead.Open(nil, data[:b.aead.NonceSize()], data[b.aead.NonceSize():], aad)
	return err == nil
}

func (b *Box) openRaw(raw string, aad []byte) (string, error) {
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(data) < b.aead.NonceSize() {
		return "", ErrBadKey
	}
	ns := b.aead.NonceSize()
	if plain, err := b.aead.Open(nil, data[:ns], data[ns:], aad); err == nil {
		return string(plain), nil
	}
	for _, fb := range b.fallbacks {
		if len(data) < fb.NonceSize() {
			continue
		}
		fns := fb.NonceSize()
		if plain, err := fb.Open(nil, data[:fns], data[fns:], aad); err == nil {
			return string(plain), nil
		}
	}
	return "", ErrBadKey
}
