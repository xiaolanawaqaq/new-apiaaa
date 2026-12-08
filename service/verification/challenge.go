// Package verification implements the self-hosted human checks that guard the
// sign-in surface: an image code, a slider puzzle and a proof-of-work challenge.
// Nothing here contacts a third party, so it works without Cloudflare or any
// external CAPTCHA service.
package verification

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Mode names one kind of challenge. The console stores which mode a scene uses.
const (
	ModeImage  = "image"
	ModeSlider = "slider"
	ModePow    = "pow"
)

// Scene names where a verification applies. Scenes are separate so an operator
// can protect registration without loading the login page.
const (
	SceneLogin     = "login"
	SceneRegister  = "register"
	SceneReset     = "reset"
	SceneSensitive = "sensitive"
)

// challengeTTL bounds how long a challenge can be answered.
const challengeTTL = 3 * time.Minute

// maxChallenges bounds the in-memory store so a flood cannot exhaust memory.
const maxChallenges = 20000

// Errors returned to the middleware.
var (
	ErrChallengeNotFound = errors.New("verification challenge not found or expired")
	ErrChallengeWrong    = errors.New("verification answer is incorrect")
)

// Challenge is one issued puzzle. Every field is safe to send to the browser;
// the answer stays on the server.
type Challenge struct {
	Id string `json:"id"`
	// Mode is image, slider or pow.
	Mode string `json:"mode"`
	// Image is a data URL when the mode needs a picture.
	Image string `json:"image,omitempty"`
	// Width and Height describe the picture and the slider track.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// Seed and Difficulty describe a proof-of-work challenge.
	Seed       string `json:"seed,omitempty"`
	Difficulty int    `json:"difficulty,omitempty"`
	// ExpiresIn is the seconds the challenge stays answerable.
	ExpiresIn int `json:"expires_in"`
}

// entry is the server-side half of a challenge.
type entry struct {
	mode      string
	answer    string
	expiresAt time.Time
	// used marks a challenge consumed so an answer cannot be replayed.
	used bool
}

// store keeps challenges in memory. The deployment is a single node, so a
// process-local store is enough; a restarted process simply asks the browser to
// fetch a new challenge.
type store struct {
	mu    sync.Mutex
	items map[string]*entry
}

var challenges = &store{items: make(map[string]*entry)}

func (s *store) put(id string, e *entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) >= maxChallenges {
		s.sweepLocked(time.Now())
		// Still full after sweeping: drop the oldest arbitrary half.
		if len(s.items) >= maxChallenges {
			dropped := 0
			for key := range s.items {
				delete(s.items, key)
				dropped++
				if dropped >= maxChallenges/2 {
					break
				}
			}
		}
	}
	s.items[id] = e
}

// take returns the entry and marks it used, so one challenge answers once.
func (s *store) take(id string) (*entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[id]
	if !ok || e.used || time.Now().After(e.expiresAt) {
		delete(s.items, id)
		return nil, false
	}
	e.used = true
	return e, true
}

// peek reads an entry without consuming it, used by modes that must verify the
// answer before deciding (proof of work retries on a wrong nonce).
func (s *store) peek(id string) (*entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[id]
	if !ok || e.used || time.Now().After(e.expiresAt) {
		delete(s.items, id)
		return nil, false
	}
	return e, true
}

func (s *store) sweepLocked(now time.Time) {
	for key, e := range s.items {
		if e.used || now.After(e.expiresAt) {
			delete(s.items, key)
		}
	}
}

// SweepChallenges drops expired and consumed challenges. The task runner calls
// it so the map cannot keep finished entries forever.
func SweepChallenges(now time.Time) int {
	challenges.mu.Lock()
	defer challenges.mu.Unlock()
	before := len(challenges.items)
	challenges.sweepLocked(now)
	return before - len(challenges.items)
}

// newId returns an unguessable challenge id.
func newId() (string, error) {
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// randomInt returns a uniform value in [0, n).
func randomInt(n int) (int, error) {
	if n <= 0 {
		return 0, errors.New("invalid random range")
	}
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return 0, err
	}
	value := int(buf[0])<<24 | int(buf[1])<<16 | int(buf[2])<<8 | int(buf[3])
	if value < 0 {
		value = -value
	}
	return value % n, nil
}

// Issue creates a challenge for the requested mode.
func Issue(mode string) (*Challenge, error) {
	switch mode {
	case ModeImage:
		return issueImage()
	case ModeSlider:
		return issueSlider()
	case ModePow:
		return issuePow()
	}
	return nil, fmt.Errorf("unknown verification mode %q", mode)
}

// Answer checks a submitted answer for a challenge. The challenge is consumed
// on success, and a wrong answer also consumes it so an attacker cannot grind
// answers against one puzzle.
func Answer(id, answer string) error {
	e, ok := challenges.take(id)
	if !ok {
		return ErrChallengeNotFound
	}
	if !answersMatch(e, answer) {
		return ErrChallengeWrong
	}
	return nil
}

func answersMatch(e *entry, answer string) bool {
	switch e.mode {
	case ModeImage:
		return strings.EqualFold(strings.TrimSpace(answer), e.answer)
	case ModeSlider:
		return slidersMatch(e.answer, answer)
	case ModePow:
		return verifyPow(e.answer, answer)
	}
	return false
}

// ChallengeForScene issues the configured challenge for one scene, or nil when
// that scene needs no check.
func ChallengeForScene(scene string) (*Challenge, error) {
	if !SceneEnabled(scene) {
		return nil, nil
	}
	return Issue(Mode())
}

// VerifyRequestAnswer validates the answer a request carries. It returns nil
// when the scene needs no check.
func VerifyRequestAnswer(scene, id, answer string) error {
	if !SceneEnabled(scene) {
		return nil
	}
	if strings.TrimSpace(id) == "" || strings.TrimSpace(answer) == "" {
		return ErrChallengeNotFound
	}
	return Answer(id, answer)
}
