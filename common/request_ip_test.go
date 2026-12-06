package common

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeRequestIP(t *testing.T) {
	testCases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "plain IPv4", raw: "203.0.113.9", want: "203.0.113.9"},
		{name: "IPv4 with port", raw: "203.0.113.9:51234", want: "203.0.113.9"},
		{name: "quoted IPv4", raw: `"203.0.113.9"`, want: "203.0.113.9"},
		{name: "bracketed IPv6 with port", raw: "[2001:db8::1]:443", want: "2001:db8::1"},
		{name: "bare IPv6", raw: "2001:db8::1", want: "2001:db8::1"},
		{name: "IPv6 zone", raw: "fe80::1%eth0", want: "fe80::1"},
		{name: "unknown placeholder", raw: "unknown", want: ""},
		{name: "hidden placeholder", raw: "_hidden", want: ""},
		{name: "not an address", raw: "example.com", want: ""},
		{name: "blank", raw: "   ", want: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, NormalizeRequestIP(testCase.raw))
		})
	}
}

// collectIPsForRequest runs one request with untrusted proxies disabled, so
// ClientIP stays on the TCP peer and the forwarding headers are only visible as
// extra sources.
func collectIPsForRequest(t *testing.T, remoteAddr string, headers map[string]string) []RequestIPInfo {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	var collected []RequestIPInfo
	router.GET("/ips", func(c *gin.Context) {
		collected = CollectRequestIPs(c)
		c.Status(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/ips", nil)
	request.RemoteAddr = remoteAddr
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	router.ServeHTTP(recorder, request)
	return collected
}

func TestCollectRequestIPsDirectRequestHasNoExtras(t *testing.T) {
	collected := collectIPsForRequest(t, "198.51.100.7:40000", nil)
	require.Len(t, collected, 1)
	assert.Equal(t, RequestIPInfo{IP: "198.51.100.7", Sources: []string{"client", "remote"}}, collected[0])
	assert.Nil(t, CollectExtraRequestIPs(nil, "198.51.100.7"), "a nil context must not panic")
}

func TestCollectRequestIPsKeepsProxyChainAndDeduplicates(t *testing.T) {
	collected := collectIPsForRequest(t, "10.0.0.5:40000", map[string]string{
		"X-Forwarded-For":  "203.0.113.10, 10.0.0.5, 198.51.100.20",
		"CF-Connecting-IP": "203.0.113.10",
		"X-Real-IP":        "198.51.100.20",
		"True-Client-IP":   "not-an-ip",
		"X-Client-IP":      "203.0.113.11",
		"Forwarded":        `for="[2001:db8::5]:1234";proto=https, for=192.0.2.9`,
	})

	byIP := make(map[string][]string, len(collected))
	for _, info := range collected {
		byIP[info.IP] = info.Sources
	}
	require.Len(t, byIP, 6)
	assert.Equal(t, []string{"cf-connecting-ip", "x-forwarded-for"}, byIP["203.0.113.10"])
	assert.Equal(t, []string{"client", "remote", "x-forwarded-for"}, byIP["10.0.0.5"])
	assert.Equal(t, []string{"x-real-ip", "x-forwarded-for"}, byIP["198.51.100.20"])
	assert.Equal(t, []string{"x-client-ip"}, byIP["203.0.113.11"])
	assert.Equal(t, []string{"forwarded"}, byIP["2001:db8::5"])
	assert.Equal(t, []string{"forwarded"}, byIP["192.0.2.9"])
	assert.NotContains(t, byIP, "not-an-ip")
}

func TestCollectExtraRequestIPsSkipsTheRecordedAddress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	var extras []RequestIPInfo
	router.GET("/ips", func(c *gin.Context) {
		extras = CollectExtraRequestIPs(c, c.ClientIP())
		c.Status(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/ips", nil)
	request.RemoteAddr = "10.0.0.5:40000"
	request.Header.Set("X-Forwarded-For", "203.0.113.10, 10.0.0.5")
	router.ServeHTTP(recorder, request)

	require.Len(t, extras, 1)
	assert.Equal(t, "203.0.113.10", extras[0].IP)
	assert.Equal(t, []string{"x-forwarded-for"}, extras[0].Sources)
}

func requestIpAddrs(t *testing.T, remoteAddr, forwardedFor, realIp string) RequestIpAddrs {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	var addrs RequestIpAddrs
	router.GET("/addrs", func(c *gin.Context) {
		addrs = RequestIpAddrsOf(c)
		c.Status(http.StatusOK)
	})
	request := httptest.NewRequest(http.MethodGet, "/addrs", nil)
	request.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		request.Header.Set("X-Forwarded-For", forwardedFor)
	}
	if realIp != "" {
		request.Header.Set("X-Real-Ip", realIp)
	}
	router.ServeHTTP(httptest.NewRecorder(), request)
	return addrs
}

func TestRequestIpAddrsReadsRelayAndForwardedClient(t *testing.T) {
	addrs := requestIpAddrs(t, "203.0.113.10:4000", "198.51.100.7, 203.0.113.10", "")
	assert.Equal(t, "203.0.113.10", addrs.RelayIp)
	assert.Equal(t, "198.51.100.7", addrs.ForwardedIp)
	assert.Equal(t, "198.51.100.7, 203.0.113.10", addrs.ForwardedFor)
}

func TestRequestIpAddrsFallsBackToXRealIp(t *testing.T) {
	addrs := requestIpAddrs(t, "203.0.113.10:4000", "", "198.51.100.7")
	assert.Equal(t, "203.0.113.10", addrs.RelayIp)
	assert.Equal(t, "198.51.100.7", addrs.ForwardedIp)
}

func TestRequestIpAddrsWithoutHeaders(t *testing.T) {
	addrs := requestIpAddrs(t, "203.0.113.10:4000", "", "")
	assert.Equal(t, "203.0.113.10", addrs.RelayIp)
	assert.Equal(t, "", addrs.ForwardedIp)
	assert.Equal(t, "", addrs.ForwardedFor)
}

func TestIsPublicIp(t *testing.T) {
	assert.True(t, IsPublicIp("203.0.113.10"))
	assert.True(t, IsPublicIp("2001:db8::1"))
	assert.False(t, IsPublicIp("127.0.0.1"))
	assert.False(t, IsPublicIp("10.1.2.3"))
	assert.False(t, IsPublicIp("172.17.0.1"))
	assert.False(t, IsPublicIp("192.168.1.1"))
	assert.False(t, IsPublicIp("fe80::1"))
	assert.False(t, IsPublicIp(""))
	assert.False(t, IsPublicIp("not-an-ip"))
}

func TestFirstPublicForwardedIP(t *testing.T) {
	assert.Equal(t, "120.239.48.134", FirstPublicForwardedIP("120.239.48.134, 10.0.0.6"))
	assert.Equal(t, "198.51.100.7", FirstPublicForwardedIP("10.0.0.6, 198.51.100.7"))
	assert.Equal(t, "", FirstPublicForwardedIP("10.0.0.6, 172.17.0.1"))
	assert.Equal(t, "", FirstPublicForwardedIP(""))
	assert.Equal(t, "", FirstPublicForwardedIP("not-an-ip, unknown"))
	// The recorded address is skipped, but a later public hop still counts.
	assert.Equal(t, "198.51.100.7", FirstPublicForwardedIP("203.0.113.10, 198.51.100.7", "203.0.113.10"))
	assert.Equal(t, "", FirstPublicForwardedIP("203.0.113.10", "203.0.113.10"))
}
