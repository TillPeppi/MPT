package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// NewToken erzeugt einen zufälligen Token (32 Byte, base64url) und seinen SHA-256-Hash (hex).
// Gespeichert wird nur der Hash; der Klartext geht einmal an den Client.
func NewToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken liefert den SHA-256-Hash (hex) eines Tokens.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// PlausibleToken: schnelle Vorprüfung ohne DB (Länge, Zeichensatz), damit Müll gar nicht erst gehasht/abgefragt wird.
func PlausibleToken(t string) bool {
	if len(t) < 20 || len(t) > 200 {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
