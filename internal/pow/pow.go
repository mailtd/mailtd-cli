package pow

import (
	"crypto/sha256"
	"strconv"
	"time"
)

const BaseDifficulty = 15

// InlineSolution is submitted inline with the account creation request.
type InlineSolution struct {
	Timestamp  int64  `json:"t"`
	Nonce      string `json:"n"`
	Difficulty int    `json:"d"`
	Token      string `json:"token,omitempty"`
}

// StepUpChallenge is returned by the server when difficulty is too low.
type StepUpChallenge struct {
	Status             string `json:"status"`
	RequiredDifficulty int    `json:"required_difficulty"`
	Token              string `json:"token"`
	ExpiresAt          int64  `json:"expires_at"`
}

// Solve finds a nonce where SHA-256(address + timestamp + nonce) has `difficulty` leading zero bits.
func Solve(address string, timestamp int64, difficulty int) string {
	ts := strconv.FormatInt(timestamp, 10)
	for nonce := uint64(0); ; nonce++ {
		n := strconv.FormatUint(nonce, 10)
		hash := sha256.Sum256([]byte(address + ts + n))
		if hasLeadingZeroBits(hash[:], difficulty) {
			return n
		}
	}
}

// SolveInline generates a complete inline PoW solution for the given address.
func SolveInline(address string, difficulty int) *InlineSolution {
	ts := time.Now().Unix()
	nonce := Solve(address, ts, difficulty)
	return &InlineSolution{
		Timestamp:  ts,
		Nonce:      nonce,
		Difficulty: difficulty,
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
