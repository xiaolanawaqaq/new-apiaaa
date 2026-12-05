package iplocation

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setOnlineEnabled flips the online switch for one test.
func setOnlineEnabled(t *testing.T, enabled bool) {
	t.Helper()
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	previous, had := common.OptionMap["IpLocationOnlineEnabled"]
	common.OptionMap["IpLocationOnlineEnabled"] = boolText(enabled)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		if had {
			common.OptionMap["IpLocationOnlineEnabled"] = previous
		} else {
			delete(common.OptionMap, "IpLocationOnlineEnabled")
		}
		common.OptionMapRWMutex.Unlock()
	})
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func TestOnlineLookupIsOffUnlessEnabled(t *testing.T) {
	setOnlineEnabled(t, false)
	assert.False(t, OnlineEnabled())
	// IPv6 has no offline answer; with the online lookup off it stays empty.
	assert.Equal(t, "", Lookup("2001:4860:4860::8888"))
}

func TestOfflineAnswerWinsOverOnlineLookup(t *testing.T) {
	setOnlineEnabled(t, true)
	onlineCacheMu.Lock()
	onlineCache = make(map[string]onlineAnswer)
	onlineCacheMu.Unlock()

	// A place the offline database knows never reaches the network.
	assert.Equal(t, "中国 江苏省 南京市 南京新锋信息", Lookup("114.114.114.114"))
	onlineCacheMu.RLock()
	cached := len(onlineCache)
	onlineCacheMu.RUnlock()
	assert.Zero(t, cached)
}

func TestOnlineAnswerIsCached(t *testing.T) {
	setOnlineEnabled(t, true)
	now := time.Now()
	onlineCacheMu.Lock()
	onlineCache = map[string]onlineAnswer{
		"203.0.113.9": {place: "日本 东京", expiresAt: now.Add(time.Hour)},
	}
	onlineCacheMu.Unlock()
	t.Cleanup(func() {
		onlineCacheMu.Lock()
		onlineCache = make(map[string]onlineAnswer)
		onlineCacheMu.Unlock()
	})

	assert.Equal(t, "日本 东京", resolve("203.0.113.9", now))

	onlineCacheMu.Lock()
	onlineCache["203.0.113.9"] = onlineAnswer{place: "旧的答案", expiresAt: now.Add(-time.Minute)}
	onlineCacheMu.Unlock()
	// An expired answer is never reused: the lookup goes out again, so the
	// stale place cannot come back. With no network the result is empty.
	fresh := resolve("203.0.113.9", now)
	assert.NotEqual(t, "旧的答案", fresh)
}

func TestFormatPlace(t *testing.T) {
	require.Equal(t, "中国 湖北省 襄阳市 电信", formatPlace("中国", "湖北省", "襄阳市", "电信"))
	assert.Equal(t, "中国 北京市", formatPlace("中国", "北京市", "北京市", ""))
	assert.Equal(t, "", formatPlace("", ""))
}
