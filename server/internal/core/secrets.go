package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Secrets chiffre les données sensibles en base (AES-256-GCM, clé maître sur disque).
type Secrets struct {
	aead cipher.AEAD
}

// LoadOrCreateMasterKey lit la clé maître (64 caractères hexadécimaux) ou la crée (0600).
func LoadOrCreateMasterKey(path string) (*Secrets, error) {
	b, err := os.ReadFile(path)
	var key []byte
	switch {
	case err == nil:
		key, err = hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("clé maître invalide dans %s", path)
		}
	case os.IsNotExist(err):
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	return NewSecrets(key)
}

// NewSecrets construit un chiffreur à partir d'une clé de 32 octets.
func NewSecrets(key []byte) (*Secrets, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Secrets{aead: aead}, nil
}

// Seal chiffre (nonce préfixé).
func (s *Secrets) Seal(plain []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, nil), nil
}

// Open déchiffre.
func (s *Secrets) Open(sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("donnée chiffrée tronquée")
	}
	return s.aead.Open(nil, sealed[:n], sealed[n:], nil)
}

// SealJSON chiffre une valeur sérialisée en JSON.
func (s *Secrets) SealJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return s.Seal(b)
}

// OpenJSON déchiffre puis désérialise.
func (s *Secrets) OpenJSON(sealed []byte, v any) error {
	b, err := s.Open(sealed)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// RandomToken retourne un jeton URL-safe de n octets d'entropie.
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// SHA256Hex hache une chaîne.
func SHA256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// RandomPassword génère un mot de passe robuste sans caractères ambigus.
func RandomPassword(length int) string {
	const (
		lower  = "abcdefghijkmnpqrstuvwxyz"
		upper  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digits = "23456789"
		symb   = "-_.!@#%+="
	)
	if length < 12 {
		length = 12
	}
	all := lower + upper + digits + symb
	pick := func(set string) byte {
		var b [1]byte
		for {
			_, _ = rand.Read(b[:])
			if int(b[0]) < 256-(256%len(set)) {
				return set[int(b[0])%len(set)]
			}
		}
	}
	out := []byte{pick(lower), pick(upper), pick(digits), pick(symb)}
	for len(out) < length {
		out = append(out, pick(all))
	}
	// Mélange de Fisher-Yates.
	for i := len(out) - 1; i > 0; i-- {
		var b [1]byte
		_, _ = rand.Read(b[:])
		j := int(b[0]) % (i + 1)
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}
