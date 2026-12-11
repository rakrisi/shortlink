package shortcode

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
)

const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var radix = big.NewInt(int64(len(alphabet)))

// Generate returns a cryptographically random Base62 code of the given length.
func Generate(length int) (string, error) {
	if length <= 0 {
		return "", errors.New("shortcode: length must be positive")
	}
	out := make([]byte, length)
	for i := range out {
		n, err := rand.Int(rand.Reader, radix)
		if err != nil {
			return "", fmt.Errorf("shortcode: read random bytes: %w", err)
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out), nil
}
