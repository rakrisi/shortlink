package auth

import (
	"crypto/subtle"
	"errors"

	"golang.org/x/crypto/bcrypt"
)

// VerifyPassword checks a submitted password against either a bcrypt hash or a
// plaintext value from configuration.
func VerifyPassword(submitted, plaintext, hash string) bool {
	if hash != "" {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(submitted)) == nil
	}
	if plaintext == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(submitted), []byte(plaintext)) == 1
}

func HashPassword(password string) (string, error) {
	if len(password) < 12 {
		return "", errors.New("password must be at least 12 characters")
	}
	sum, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(sum), nil
}
