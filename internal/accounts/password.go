package accounts

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

// Aufwand für neue Prüfwerte. Er steht in jedem Prüfwert, alte bleiben also
// gültig, wenn er hier erhöht wird.
const (
	argonTime   = 2
	argonMemory = 19 * 1024 // KiB
	argonLen    = 32
)

// Wird geprüft, wenn es das Konto nicht gibt. So verrät die Dauer der Antwort
// nichts.
const nobody = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func checkPassword(pw, repeat string) error {
	switch n := utf8.RuneCountInString(pw); {
	case n < 8:
		return Problem("Das Passwort muss mindestens 8 Zeichen lang sein.")
	case n > 200:
		return Problem("Das Passwort darf höchstens 200 Zeichen lang sein.")
	case pw != repeat:
		return Problem("Die beiden Passwörter stimmen nicht überein.")
	}
	return nil
}

// slot wartet, bis eine der wenigen gleichzeitigen Berechnungen frei ist.
func (s *Service) slot(ctx context.Context) (done func(), err error) {
	select {
	case s.hashing <- struct{}{}:
		return func() { <-s.hashing }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) hash(ctx context.Context, pw string) (string, error) {
	done, err := s.slot(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // schlägt nie fehl
	key := argon2.IDKey([]byte(norm.NFC.String(pw)), salt, argonTime, argonMemory, 1, argonLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=1$%s$%s", argon2.Version, argonMemory, argonTime, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func (s *Service) matches(ctx context.Context, stored, pw string) (bool, error) {
	real := stored != "" && len(pw) <= 1000
	if !real {
		stored, pw = nobody, ""
	}
	parts := strings.Split(stored, "$")
	var memory, time uint32
	var threads uint8
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, fmt.Errorf("unbekannter Prüfwert eines Passworts")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false, err
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}
	done, err := s.slot(ctx)
	if err != nil {
		return false, err
	}
	defer done()
	got := argon2.IDKey([]byte(norm.NFC.String(pw)), salt, time, memory, threads, uint32(len(want)))
	return real && subtle.ConstantTimeCompare(got, want) == 1, nil
}
