package service

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Channel verify option keys. They live in the options table like every other
// runtime setting, so an administrator can change them without a restart.
const (
	ChannelVerifyEnabledOptionKey     = "ChannelVerifyEnabled"
	ChannelVerifyIntervalOptionKey    = "ChannelVerifyIntervalHours"
	ChannelVerifyAutoDisableOptionKey = "ChannelVerifyAutoDisable"
	ChannelVerifyConcurrencyOptionKey = "ChannelVerifyConcurrency"
)

// Defaults apply when the option is missing or unusable.
const (
	defaultChannelVerifyIntervalHours = 6
	defaultChannelVerifyConcurrency   = 4
	maxChannelVerifyIntervalHours     = 24 * 30
	maxChannelVerifyConcurrency       = 16
)

// ChannelVerifyEnabled reports whether the scheduled verification runs.
func ChannelVerifyEnabled() bool {
	return optionBool(ChannelVerifyEnabledOptionKey, false)
}

// ChannelVerifyAutoDisable reports whether a rejected key disables its channel.
func ChannelVerifyAutoDisable() bool {
	return optionBool(ChannelVerifyAutoDisableOptionKey, false)
}

// ChannelVerifyIntervalHours is how often the scheduled run repeats.
func ChannelVerifyIntervalHours() int {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[ChannelVerifyIntervalOptionKey]
	common.OptionMapRWMutex.RUnlock()
	hours, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || hours <= 0 || hours > maxChannelVerifyIntervalHours {
		return defaultChannelVerifyIntervalHours
	}
	return hours
}

// ChannelVerifyConcurrency is how many channels are tested at once.
func ChannelVerifyConcurrency() int {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[ChannelVerifyConcurrencyOptionKey]
	common.OptionMapRWMutex.RUnlock()
	workers, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || workers <= 0 || workers > maxChannelVerifyConcurrency {
		return defaultChannelVerifyConcurrency
	}
	return workers
}

// NormalizeChannelVerifyInterval clamps a submitted interval, returning the
// value to store and whether the input was acceptable.
func NormalizeChannelVerifyInterval(raw string) (int, bool) {
	hours, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || hours <= 0 || hours > maxChannelVerifyIntervalHours {
		return defaultChannelVerifyIntervalHours, false
	}
	return hours, true
}

// NormalizeChannelVerifyConcurrency clamps a submitted worker count.
func NormalizeChannelVerifyConcurrency(raw string) (int, bool) {
	workers, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || workers <= 0 || workers > maxChannelVerifyConcurrency {
		return defaultChannelVerifyConcurrency, false
	}
	return workers, true
}

func optionBool(key string, fallback bool) bool {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[key]
	common.OptionMapRWMutex.RUnlock()
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	return strings.EqualFold(strings.TrimSpace(raw), "true")
}

// ChannelVerifyStatusCodeFromMessage reads the upstream status out of a relay
// error text such as "bad response status code 401, message: ...". The relay
// keeps the code inside the message for some error kinds, so the structured
// field alone is not enough.
func ChannelVerifyStatusCodeFromMessage(message string) int {
	const marker = "status code "
	index := strings.Index(message, marker)
	if index < 0 {
		return 0
	}
	digits := message[index+len(marker):]
	code := 0
	seen := 0
	for _, char := range digits {
		if char < '0' || char > '9' {
			break
		}
		code = code*10 + int(char-'0')
		seen++
		if seen == 3 {
			break
		}
	}
	if seen != 3 || code < 100 || code > 599 {
		return 0
	}
	return code
}

// ClassifyChannelVerifyError turns a test failure into one of the stored
// result classes. Only invalid_key and forbidden say the credential itself was
// rejected; a model or upstream problem leaves the key unjudged, so it must not
// disable anything.
func ClassifyChannelVerifyError(statusCode int, message string) string {
	if statusCode == 0 {
		statusCode = ChannelVerifyStatusCodeFromMessage(message)
	}
	switch statusCode {
	case http.StatusUnauthorized:
		return model.ChannelVerifyResultInvalidKey
	case http.StatusForbidden:
		return model.ChannelVerifyResultForbidden
	case http.StatusPaymentRequired:
		return model.ChannelVerifyResultQuota
	case http.StatusTooManyRequests:
		return model.ChannelVerifyResultQuota
	case http.StatusNotFound:
		return model.ChannelVerifyResultModelMissing
	}
	if statusCode >= 500 {
		return model.ChannelVerifyResultUpstreamError
	}
	lower := strings.ToLower(message)
	for _, marker := range []string{"timeout", "timed out", "context deadline exceeded"} {
		if strings.Contains(lower, marker) {
			return model.ChannelVerifyResultTimeout
		}
	}
	for _, marker := range []string{"not supported", "unsupported"} {
		if strings.Contains(lower, marker) {
			return model.ChannelVerifyResultUnsupported
		}
	}
	if statusCode >= 400 {
		return model.ChannelVerifyResultError
	}
	return model.ChannelVerifyResultError
}

// ChannelVerifyResultDisables reports whether a result justifies disabling the
// channel automatically. A permission or quota answer can be temporary or a
// plan problem, so only a rejected credential disables.
func ChannelVerifyResultDisables(result string) bool {
	return result == model.ChannelVerifyResultInvalidKey
}

// ChannelVerifyResultLabel is the stable English label stored with a disable
// reason, so the notice reads the same regardless of the console language.
func ChannelVerifyResultLabel(result string) string {
	switch result {
	case model.ChannelVerifyResultOk:
		return "key verified"
	case model.ChannelVerifyResultInvalidKey:
		return "key rejected by upstream"
	case model.ChannelVerifyResultForbidden:
		return "upstream refused the key's plan"
	case model.ChannelVerifyResultQuota:
		return "quota or rate limit reached"
	case model.ChannelVerifyResultModelMissing:
		return "probe model unavailable"
	case model.ChannelVerifyResultUpstreamError:
		return "upstream error"
	case model.ChannelVerifyResultTimeout:
		return "verification timed out"
	case model.ChannelVerifyResultUnsupported:
		return "channel type not verifiable"
	}
	return "verification failed"
}
