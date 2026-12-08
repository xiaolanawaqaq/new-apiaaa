package service

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
)

func TestClassifyChannelVerifyError(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		statusCode int
		message    string
		want       string
	}{
		{name: "accepted key", statusCode: 0, message: "", want: model.ChannelVerifyResultError},
		{name: "401 rejects the key", statusCode: http.StatusUnauthorized, message: "Invalid token", want: model.ChannelVerifyResultInvalidKey},
		{name: "403 is a plan problem", statusCode: http.StatusForbidden, message: "subscription expired", want: model.ChannelVerifyResultForbidden},
		{name: "402 is a balance problem", statusCode: http.StatusPaymentRequired, message: "no credits", want: model.ChannelVerifyResultQuota},
		{name: "429 is a limit", statusCode: http.StatusTooManyRequests, message: "slow down", want: model.ChannelVerifyResultQuota},
		{name: "404 is the probe model", statusCode: http.StatusNotFound, message: "model not found", want: model.ChannelVerifyResultModelMissing},
		{name: "5xx is upstream", statusCode: http.StatusBadGateway, message: "bad gateway", want: model.ChannelVerifyResultUpstreamError},
		{name: "timeout without a status", statusCode: 0, message: "request timed out", want: model.ChannelVerifyResultTimeout},
		{name: "unsupported type", statusCode: 0, message: "Midjourney channel test is not supported", want: model.ChannelVerifyResultUnsupported},
		{name: "other 4xx", statusCode: http.StatusBadRequest, message: "bad request", want: model.ChannelVerifyResultError},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, ClassifyChannelVerifyError(testCase.statusCode, testCase.message))
		})
	}
}

// TestOnlyRejectedKeyDisablesChannel keeps the automatic disable narrow: a plan,
// quota, model or upstream problem must never disable a channel.
func TestOnlyRejectedKeyDisablesChannel(t *testing.T) {
	assert.True(t, ChannelVerifyResultDisables(model.ChannelVerifyResultInvalidKey))
	for _, result := range []string{
		model.ChannelVerifyResultOk,
		model.ChannelVerifyResultForbidden,
		model.ChannelVerifyResultQuota,
		model.ChannelVerifyResultModelMissing,
		model.ChannelVerifyResultUpstreamError,
		model.ChannelVerifyResultTimeout,
		model.ChannelVerifyResultUnsupported,
		model.ChannelVerifyResultError,
	} {
		assert.False(t, ChannelVerifyResultDisables(result), "%s must not disable a channel", result)
	}
}

func TestChannelVerifyOptionDefaultsAndClamping(t *testing.T) {
	previous := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = previous })

	// Nothing stored yet: the defaults apply rather than a zero interval.
	assert.False(t, ChannelVerifyEnabled())
	assert.False(t, ChannelVerifyAutoDisable())
	assert.Equal(t, defaultChannelVerifyIntervalHours, ChannelVerifyIntervalHours())
	assert.Equal(t, defaultChannelVerifyConcurrency, ChannelVerifyConcurrency())

	common.OptionMap[ChannelVerifyIntervalOptionKey] = "12"
	common.OptionMap[ChannelVerifyConcurrencyOptionKey] = "8"
	common.OptionMap[ChannelVerifyEnabledOptionKey] = "true"
	assert.Equal(t, 12, ChannelVerifyIntervalHours())
	assert.Equal(t, 8, ChannelVerifyConcurrency())
	assert.True(t, ChannelVerifyEnabled())

	common.OptionMap[ChannelVerifyIntervalOptionKey] = "9999"
	common.OptionMap[ChannelVerifyConcurrencyOptionKey] = "0"
	assert.Equal(t, defaultChannelVerifyIntervalHours, ChannelVerifyIntervalHours())
	assert.Equal(t, defaultChannelVerifyConcurrency, ChannelVerifyConcurrency())
}

func TestNormalizeChannelVerifySettingInput(t *testing.T) {
	hours, ok := NormalizeChannelVerifyInterval("24")
	assert.True(t, ok)
	assert.Equal(t, 24, hours)

	hours, ok = NormalizeChannelVerifyInterval("0")
	assert.False(t, ok)
	assert.Equal(t, defaultChannelVerifyIntervalHours, hours)

	hours, ok = NormalizeChannelVerifyInterval("not-a-number")
	assert.False(t, ok)
	assert.Equal(t, defaultChannelVerifyIntervalHours, hours)

	workers, ok := NormalizeChannelVerifyConcurrency("4")
	assert.True(t, ok)
	assert.Equal(t, 4, workers)

	workers, ok = NormalizeChannelVerifyConcurrency("64")
	assert.False(t, ok)
	assert.Equal(t, defaultChannelVerifyConcurrency, workers)
}
