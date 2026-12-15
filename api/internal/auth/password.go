// Package auth enthält Passwort-Hashing, Sitzungs-Tokens und das Login-Rate-Limit.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/scrypt"
)

// argon2id-Parameter (OWASP-Empfehlung: m=19 MiB, t=2, p=1; hier etwas höher).
const (
	argonTime    = 2
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 2
	argonKeyLen  = 32
	saltLen      = 16

	// MinPasswordLen / MaxPasswordLen gelten für neue Passwörter (wie die Mock-API).
	MinPasswordLen = 8
	MaxPasswordLen = 200
)

// hashSlots begrenzt gleichzeitige Hash-Berechnungen (argon2id braucht 64 MiB je Aufruf):
// höchstens 4 parallel ≈ 256 MiB, weitere warten. Schutz gegen Speicher-DoS über Login-Bursts.
var hashSlots = make(chan struct{}, 4)

func withSlot[T any](fn func() T) T {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return fn()
}

// ErrPasswordPolicy: neues Passwort zu kurz/zu lang (Text für den Client in Message).
type PolicyError struct{ Message string }

func (e *PolicyError) Error() string { return e.Message }

// CheckNewPassword prüft ein neues Passwort gegen die Mindestregeln.
func CheckNewPassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen {
		return &PolicyError{"Das Passwort braucht mindestens 8 Zeichen."}
	}
	if len(pw) > MaxPasswordLen {
		return &PolicyError{"Das Passwort ist zu lang."}
	}
	return nil
}

// HashPassword erzeugt einen argon2id-Hash im PHC-Format:
// $argon2id$v=19$m=65536,t=2,p=2$<salt b64>$<hash b64>
func HashPassword(pw string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := withSlot(func() []byte {
		return argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	})
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// dummyHash wird bei unbekanntem Konto geprüft, damit die Laufzeit nichts verrät.
var dummyHash = func() string {
	h, err := HashPassword("dummy-password-for-timing")
	if err != nil {
		panic(err)
	}
	return h
}()

// VerifyPassword prüft pw gegen stored (nil = kein Konto/kein Passwort → immer false, aber gleiche Laufzeit).
// needsRehash = true, wenn der Hash in einem alten Format (scrypt aus der Mock-API) oder mit alten Parametern vorliegt.
func VerifyPassword(pw string, stored *string) (ok bool, needsRehash bool) {
	if len(pw) > MaxPasswordLen {
		pw = pw[:MaxPasswordLen]
	}
	if stored == nil || *stored == "" {
		_, _ = verifyArgon(pw, dummyHash)
		return false, false
	}
	s := *stored
	switch {
	case strings.HasPrefix(s, "$argon2id$"):
		ok, current := verifyArgon(pw, s)
		return ok, ok && !current
	case strings.HasPrefix(s, "scrypt$"):
		ok := verifyLegacyScrypt(pw, s)
		return ok, ok
	default:
		_, _ = verifyArgon(pw, dummyHash)
		return false, false
	}
}

// verifyArgon liefert (passt, Parameter aktuell).
func verifyArgon(pw, encoded string) (bool, bool) {
	parts := strings.Split(encoded, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, hash
	if len(parts) != 6 {
		return false, false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, false
	}
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, false
	}
	// Schutz gegen manipulierte Hashes in der DB (Speicher-DoS).
	if m == 0 || m > 1024*1024 || t == 0 || t > 10 || p == 0 || p > 16 {
		return false, false
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, false
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > 128 {
		return false, false
	}
	got := withSlot(func() []byte { return argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want))) })
	ok := subtle.ConstantTimeCompare(got, want) == 1
	current := m == argonMemory && t == argonTime && p == argonThreads && len(want) == argonKeyLen
	return ok, current
}

// LegacyScryptHash baut das Speicherformat für Hashes aus der Mock-API (Seed-Import):
// scrypt$<salt>$<hash hex>, Node-Standardparameter N=16384, r=8, p=1, 64 Byte.
// Der Salt ist der Hex-String selbst (Node nutzt ihn als UTF-8-Text).
func LegacyScryptHash(salt, hashHex string) (string, error) {
	if salt == "" || strings.Contains(salt, "$") {
		return "", errors.New("ungültiger scrypt-Salt")
	}
	if _, err := hex.DecodeString(hashHex); err != nil || len(hashHex) != 128 {
		return "", errors.New("ungültiger scrypt-Hash")
	}
	return "scrypt$" + salt + "$" + hashHex, nil
}

func verifyLegacyScrypt(pw, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 {
		return false
	}
	want, err := hex.DecodeString(parts[2])
	if err != nil || len(want) != 64 {
		return false
	}
	got := withSlot(func() []byte {
		k, e := scrypt.Key([]byte(pw), []byte(parts[1]), 16384, 8, 1, 64)
		err = e
		return k
	})
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
