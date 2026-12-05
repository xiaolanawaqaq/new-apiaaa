package common

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"
)

// LogOther keys holding the addressing of a relayed request. They are
// administrator-visible metadata on the usage log.
const (
	LogOtherUpstreamRelayIpKey = "upstream_relay_ip"
	LogOtherForwardedForKey    = "forwarded_for"
	LogOtherForwardedClientKey = "forwarded_client_ip"
)

// RequestIpAddrs describes where a request came from. RelayIp is the address
// this server actually connected to, which for a reseller's traffic is the
// reseller's server. ForwardedIp is the leftmost address the reseller passed in
// X-Forwarded-For, its own client.
type RequestIpAddrs struct {
	ClientIp     string
	RelayIp      string
	ForwardedIp  string
	ForwardedFor string
}

// IsPublicIp reports whether ip is a globally routable address. Private,
// loopback, link-local and unspecified addresses are local peers.
func IsPublicIp(ip string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	return !parsed.IsLoopback() && !parsed.IsPrivate() && !parsed.IsLinkLocalUnicast() && !parsed.IsUnspecified()
}

// RequestIpAddrsOf reads the addressing of a request without deciding which
// address is authoritative; c.ClientIP() keeps doing that.
func RequestIpAddrsOf(c *gin.Context) RequestIpAddrs {
	if c == nil || c.Request == nil {
		return RequestIpAddrs{}
	}
	addrs := RequestIpAddrs{ClientIp: c.ClientIP()}
	if host, _, err := net.SplitHostPort(c.Request.RemoteAddr); err == nil {
		addrs.RelayIp = host
	} else {
		addrs.RelayIp = c.Request.RemoteAddr
	}
	chain := strings.TrimSpace(c.Request.Header.Get("X-Forwarded-For"))
	if chain == "" {
		chain = strings.TrimSpace(c.Request.Header.Get("X-Real-Ip"))
	}
	addrs.ForwardedFor = chain
	for _, hop := range strings.Split(chain, ",") {
		hop = strings.TrimSpace(hop)
		if hop == "" || strings.EqualFold(hop, "unknown") {
			continue
		}
		addrs.ForwardedIp = hop
		break
	}
	return addrs
}
