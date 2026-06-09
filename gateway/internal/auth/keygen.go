package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"math/big"
)

const (
	keyPrefix = "llmr_"
	randomLen = 44
	prefixLen = 8
	base62    = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// GenerateAPIKey creates a new API key in the format "llmr_<44 base62 chars>".
func GenerateAPIKey() (string, error) {
	b := make([]byte, randomLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(base62))))
		if err != nil {
			return "", fmt.Errorf("keygen: %w", err)
		}
		b[i] = base62[n.Int64()]
	}
	return keyPrefix + string(b), nil
}

// HashAPIKey returns the hex-encoded SHA-256 hash of a key.
func HashAPIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return fmt.Sprintf("%x", h)
}

// ExtractPrefix returns the first 8 characters of a key for identification.
func ExtractPrefix(key string) string {
	if len(key) < prefixLen {
		return key
	}
	return key[:prefixLen]
}

// MaskAPIKey returns a masked version of the key safe for logging.
// e.g. "llmr_abc***789" — shows prefix and last 3 chars only.
func MaskAPIKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return key[:len(key)/2] + "***"
	}
	return key[:8] + "***" + key[len(key)-3:]
}
