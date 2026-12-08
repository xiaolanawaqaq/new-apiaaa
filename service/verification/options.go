package verification

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// Option keys for the self-hosted human check. They live in the options table
// like every other runtime setting.
const (
	OptionEnabled = "VerificationEnabled"
	OptionMode    = "VerificationMode"
	OptionScenes  = "VerificationScenes"
)

// Defaults: the feature ships off, so an upgrade changes nothing until an
// operator turns it on. When turned on, only the sign-in form is protected.
const (
	defaultMode   = ModeImage
	defaultScenes = SceneLogin
)

// Enabled reports whether the human check runs at all.
func Enabled() bool {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[OptionEnabled]
	common.OptionMapRWMutex.RUnlock()
	return strings.EqualFold(strings.TrimSpace(raw), "true")
}

// Mode returns the configured challenge kind.
func Mode() string {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[OptionMode]
	common.OptionMapRWMutex.RUnlock()
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ModeImage:
		return ModeImage
	case ModeSlider:
		return ModeSlider
	case ModePow:
		return ModePow
	}
	return defaultMode
}

// Scenes returns the scenes the operator protected.
func Scenes() []string {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[OptionScenes]
	common.OptionMapRWMutex.RUnlock()
	return ParseScenes(raw)
}

// ParseScenes turns a stored comma list into known scene names, keeping the
// canonical order so the console shows a stable list.
func ParseScenes(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{defaultScenes}
	}
	wanted := make(map[string]struct{})
	for part := range strings.SplitSeq(trimmed, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		switch name {
		case SceneLogin, SceneRegister, SceneReset, SceneSensitive:
			wanted[name] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(wanted))
	for _, name := range []string{SceneLogin, SceneRegister, SceneReset, SceneSensitive} {
		if _, ok := wanted[name]; ok {
			ordered = append(ordered, name)
		}
	}
	if len(ordered) == 0 {
		return []string{defaultScenes}
	}
	return ordered
}

// SceneEnabled reports whether one scene needs the check.
func SceneEnabled(scene string) bool {
	if !Enabled() {
		return false
	}
	for _, name := range Scenes() {
		if name == scene {
			return true
		}
	}
	return false
}

// SerializeScenes stores the canonical comma list.
func SerializeScenes(names []string) string {
	return strings.Join(ParseScenes(strings.Join(names, ",")), ",")
}

// NormalizeMode accepts a submitted mode, returning the value to store and
// whether the input was usable.
func NormalizeMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ModeImage:
		return ModeImage, true
	case ModeSlider:
		return ModeSlider, true
	case ModePow:
		return ModePow, true
	}
	return defaultMode, false
}

// DifficultyOrDefault exposes the proof-of-work difficulty for the console.
func DifficultyOrDefault() int { return powDifficulty }
