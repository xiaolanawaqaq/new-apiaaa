package verification

import (
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answerOf reads the stored answer for a challenge id. Tests use it because the
// correct answer is deliberately never sent to the browser.
func answerOf(t *testing.T, id string) string {
	t.Helper()
	challenges.mu.Lock()
	defer challenges.mu.Unlock()
	entry, ok := challenges.items[id]
	require.True(t, ok, "challenge %s must exist", id)
	return entry.answer
}

func resetStore(t *testing.T) {
	t.Helper()
	challenges.mu.Lock()
	challenges.items = make(map[string]*entry)
	challenges.mu.Unlock()
	t.Cleanup(func() {
		challenges.mu.Lock()
		challenges.items = make(map[string]*entry)
		challenges.mu.Unlock()
	})
}

func TestImageChallengeRoundTrip(t *testing.T) {
	resetStore(t)
	challenge, err := Issue(ModeImage)
	require.NoError(t, err)
	require.NotNil(t, challenge)
	assert.Equal(t, ModeImage, challenge.Mode)
	assert.True(t, strings.HasPrefix(challenge.Image, "data:image/png;base64,"),
		"the picture is sent inline so no extra request is needed")
	assert.Equal(t, imageCaptchaWidth, challenge.Width)

	answer := answerOf(t, challenge.Id)
	require.NoError(t, Answer(challenge.Id, answer))
}

// TestChallengeAnswersOnce is what stops an attacker from reusing one solved
// puzzle for a second login.
func TestChallengeAnswersOnce(t *testing.T) {
	resetStore(t)
	challenge, err := Issue(ModeImage)
	require.NoError(t, err)
	answer := answerOf(t, challenge.Id)
	require.NoError(t, Answer(challenge.Id, answer))
	assert.ErrorIs(t, Answer(challenge.Id, answer), ErrChallengeNotFound)
}

func TestWrongAnswerIsRejectedAndConsumesTheChallenge(t *testing.T) {
	resetStore(t)
	challenge, err := Issue(ModeImage)
	require.NoError(t, err)
	answer := answerOf(t, challenge.Id)
	wrong := "ZZZZ"
	if strings.EqualFold(answer, wrong) {
		wrong = "YYYY"
	}
	assert.ErrorIs(t, Answer(challenge.Id, wrong), ErrChallengeWrong)
	// Consumed even when wrong, so one puzzle cannot be brute-forced.
	assert.ErrorIs(t, Answer(challenge.Id, answer), ErrChallengeNotFound)
}

func TestExpiredChallengeIsRejected(t *testing.T) {
	resetStore(t)
	challenge, err := Issue(ModeImage)
	require.NoError(t, err)
	answer := answerOf(t, challenge.Id)
	challenges.mu.Lock()
	challenges.items[challenge.Id].expiresAt = time.Now().Add(-time.Second)
	challenges.mu.Unlock()
	assert.ErrorIs(t, Answer(challenge.Id, answer), ErrChallengeNotFound)
}

func TestSliderChallengeAcceptsOnlyTheRightOffset(t *testing.T) {
	resetStore(t)
	challenge, err := Issue(ModeSlider)
	require.NoError(t, err)
	require.NotNil(t, challenge)
	assert.Equal(t, ModeSlider, challenge.Mode)
	assert.True(t, strings.HasPrefix(challenge.Image, "data:image/png;base64,"))

	target := answerOf(t, challenge.Id)
	assert.NoError(t, Answer(challenge.Id, target), "the exact offset passes")

	// A different challenge for the tolerance checks, since answering consumes it.
	second, err := Issue(ModeSlider)
	require.NoError(t, err)
	secondTarget := answerOf(t, second.Id)
	offset := aToi(t, secondTarget, 0) + sliderTolerance
	assert.NoError(t, Answer(second.Id, itoa(offset)), "a few pixels off still passes")

	third, err := Issue(ModeSlider)
	require.NoError(t, err)
	thirdTarget := answerOf(t, third.Id)
	assert.ErrorIs(t, Answer(third.Id, itoa(aToi(t, thirdTarget, 0)+sliderTolerance+5)),
		ErrChallengeWrong, "far from the gap fails")
}

func TestPowChallengeRoundTrip(t *testing.T) {
	resetStore(t)
	challenge, err := Issue(ModePow)
	require.NoError(t, err)
	require.NotNil(t, challenge)
	assert.Equal(t, ModePow, challenge.Mode)
	assert.NotEmpty(t, challenge.Seed)
	assert.Equal(t, powDifficulty, challenge.Difficulty)

	nonce, ok := SolvePow(challenge.Seed, challenge.Difficulty, 2000000)
	require.True(t, ok, "the difficulty must stay solvable quickly")
	require.NoError(t, Answer(challenge.Id, nonce))
}

func TestPowRejectsNonNumericAndWrongNonce(t *testing.T) {
	resetStore(t)
	first, err := Issue(ModePow)
	require.NoError(t, err)
	assert.ErrorIs(t, Answer(first.Id, "not-a-number"), ErrChallengeWrong)

	second, err := Issue(ModePow)
	require.NoError(t, err)
	assert.ErrorIs(t, Answer(second.Id, "1"), ErrChallengeWrong)
}

// TestScenesAndModesDriveTheFeature keeps the shipped default safe: off, and
// when switched on only the sign-in form is guarded.
func TestScenesAndModesDriveTheFeature(t *testing.T) {
	previous := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = previous })

	assert.False(t, Enabled(), "the feature ships disabled")
	assert.Equal(t, ModeImage, Mode())
	assert.Equal(t, []string{SceneLogin}, Scenes())
	assert.False(t, SceneEnabled(SceneLogin))

	common.OptionMap[OptionEnabled] = "true"
	assert.True(t, SceneEnabled(SceneLogin))
	assert.False(t, SceneEnabled(SceneRegister), "registration stays open until asked")

	common.OptionMap[OptionScenes] = "register, login ,bogus"
	assert.Equal(t, []string{SceneLogin, SceneRegister}, Scenes(), "unknown scenes are dropped and order is canonical")

	common.OptionMap[OptionMode] = "slider"
	assert.Equal(t, ModeSlider, Mode())
	// An unusable stored value falls back instead of breaking the form.
	common.OptionMap[OptionMode] = "nonsense"
	assert.Equal(t, ModeImage, Mode())
}

func TestChallengeForSceneRespectsTheSwitch(t *testing.T) {
	resetStore(t)
	previous := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = previous })

	challenge, err := ChallengeForScene(SceneLogin)
	require.NoError(t, err)
	assert.Nil(t, challenge, "no challenge while the feature is off")
	assert.NoError(t, VerifyRequestAnswer(SceneLogin, "", ""), "verification is a no-op when off")

	common.OptionMap[OptionEnabled] = "true"
	issued, err := ChallengeForScene(SceneLogin)
	require.NoError(t, err)
	require.NotNil(t, issued)
	assert.ErrorIs(t, VerifyRequestAnswer(SceneLogin, "", ""), ErrChallengeNotFound)
}

func TestNormalizeModeAndSceneSerialization(t *testing.T) {
	mode, ok := NormalizeMode("POW")
	assert.True(t, ok)
	assert.Equal(t, ModePow, mode)

	_, ok = NormalizeMode("captcha9000")
	assert.False(t, ok)

	assert.Equal(t, "login,reset", SerializeScenes([]string{"reset", "login"}))
	assert.Equal(t, "login", SerializeScenes(nil))
}

// TestSweepChallengesDropsFinishedEntries bounds the in-memory store.
func TestSweepChallengesDropsFinishedEntries(t *testing.T) {
	resetStore(t)
	first, err := Issue(ModeImage)
	require.NoError(t, err)
	require.NoError(t, Answer(first.Id, answerOf(t, first.Id)))

	second, err := Issue(ModeImage)
	require.NoError(t, err)

	removed := SweepChallenges(time.Now())
	assert.GreaterOrEqual(t, removed, 1)

	challenges.mu.Lock()
	_, firstLeft := challenges.items[first.Id]
	_, secondLeft := challenges.items[second.Id]
	challenges.mu.Unlock()
	assert.False(t, firstLeft, "a consumed challenge is swept")
	assert.True(t, secondLeft, "a live challenge is kept")
}

func aToi(t *testing.T, value string, fallback int) int {
	t.Helper()
	result := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return fallback
		}
		result = result*10 + int(char-'0')
	}
	return result
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 12)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
