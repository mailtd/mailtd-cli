package pow

import (
	"crypto/sha256"
	"strconv"
)

// Challenge is the server's PoW challenge.
type Challenge struct {
	ID         string `json:"id"`
	Salt       string `json:"salt"`
	Difficulty int    `json:"difficulty"`
	ExpiresAt  int64  `json:"expires_at"`
}

// Solution is the solved PoW to submit with account creation.
type Solution struct {
	ID    string `json:"id"`
	Nonce string `json:"nonce"`
}

// Solve finds a nonce where SHA-256(salt + nonce) has `difficulty` leading zero bits.
func Solve(salt string, difficulty int) string {
	for nonce := 0; ; nonce++ {
		s := salt + strconv.Itoa(nonce)
		hash := sha256.Sum256([]byte(s))
		if hasLeadingZeroBits(hash[:], difficulty) {
			return strconv.Itoa(nonce)
		}
	}
}

func hasLeadingZeroBits(hash []byte, n int) bool {
	fullBytes := n / 8
	remainBits := n % 8

	for i := 0; i < fullBytes; i++ {
		if hash[i] != 0 {
			return false
		}
	}

	if remainBits > 0 && fullBytes < len(hash) {
		mask := byte(0xFF << (8 - remainBits))
		if hash[fullBytes]&mask != 0 {
			return false
		}
	}

	return true
}
