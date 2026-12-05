package common

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func requestIpAddrs(t *testing.T, remoteAddr, forwardedFor, realIp string) RequestIpAddrs {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	c.Request.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		c.Request.Header.Set("X-Forwarded-For", forwardedFor)
	}
	if realIp != "" {
		c.Request.Header.Set("X-Real-Ip", realIp)
	}
	return RequestIpAddrsOf(c)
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
