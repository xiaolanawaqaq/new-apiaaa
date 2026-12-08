package verification

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// powDifficulty is how many leading zero hex digits the hash must have. Three
// digits is 12 bits of work: a browser needs a few thousand hashes (well under a
// second) and a flood costs the same per attempt, which is the point. Anything
// higher stops being invisible to the user, so this stays small on purpose.
const powDifficulty = 3

// issuePow returns a seed the browser must hash. The answer is the nonce whose
// hash has powDifficulty leading zero hex digits.
func issuePow() (*Challenge, error) {
	seed, err := newId()
	if err != nil {
		return nil, err
	}
	id, err := newId()
	if err != nil {
		return nil, err
	}
	challenges.put(id, &entry{
		mode:      ModePow,
		answer:    seed,
		expiresAt: now().Add(challengeTTL),
	})
	return &Challenge{
		Id:         id,
		Mode:       ModePow,
		Seed:       seed,
		Difficulty: powDifficulty,
		ExpiresIn:  int(challengeTTL.Seconds()),
	}, nil
}

// verifyPow checks a submitted nonce against the seed the server issued. The
// browser sends the nonce; the server recomputes the hash rather than trusting
// a claimed counter.
func verifyPow(seed, answer string) bool {
	nonce := strings.TrimSpace(answer)
	if nonce == "" {
		return false
	}
	if _, err := strconv.ParseUint(nonce, 10, 64); err != nil {
		return false
	}
	sum := sha256.Sum256([]byte(seed + ":" + nonce))
	hexed := hex.EncodeToString(sum[:])
	return strings.HasPrefix(hexed, strings.Repeat("0", powDifficulty))
}

// SolvePow finds a nonce for a seed. It exists for tests and for the console's
// self-check; browsers compute the same value with Web Crypto.
func SolvePow(seed string, difficulty int, limit int) (string, bool) {
	target := strings.Repeat("0", difficulty)
	for nonce := 0; nonce < limit; nonce++ {
		sum := sha256.Sum256([]byte(seed + ":" + strconv.Itoa(nonce)))
		if strings.HasPrefix(hex.EncodeToString(sum[:]), target) {
			return strconv.Itoa(nonce), true
		}
	}
	return "", false
}

// now is replaceable in tests.
var now = time.Now

// encodePNGDataUrl is shared by the picture modes.
func encodePNGDataUrl(payload []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(payload)
}
