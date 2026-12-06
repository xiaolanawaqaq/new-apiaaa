package common

import (
	"net"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

// LogOther keys holding the addressing of a relayed request. They are
// administrator-visible metadata on the usage log.
const (
	LogOtherUpstreamRelayIpKey = "upstream_relay_ip"
	LogOtherForwardedForKey    = "forwarded_for"
	LogOtherForwardedClientKey = "forwarded_client_ip"
	LogOtherIpInfoKey          = "ip_info"
)

// RequestIPInfo records one IP seen in a request and where it came from.
// Sources use stable identifiers (client/remote/x-real-ip/...); the web console
// localizes them.
type RequestIPInfo struct {
	IP      string   `json:"ip"`
	Sources []string `json:"sources"`
}

type requestIPValue struct {
	source string
	raw    string
}

// maxRequestIPCandidates caps how many distinct IPs one request may report so a
// forged forwarding header cannot bloat every usage log.
const maxRequestIPCandidates = 32

// CollectRequestIPs returns every IP the request exposes, deduplicated by
// address. The first entry is c.ClientIP(), the address the usage log records;
// the rest come from the TCP connection and common proxy/CDN headers, so an
// administrator can tell the real client from the proxy chain.
func CollectRequestIPs(c *gin.Context) []RequestIPInfo {
	if c == nil || c.Request == nil {
		return nil
	}
	values := []requestIPValue{
		{source: "client", raw: c.ClientIP()},
		{source: "remote", raw: c.Request.RemoteAddr},
		{source: "x-real-ip", raw: c.Request.Header.Get("X-Real-IP")},
		{source: "cf-connecting-ip", raw: c.Request.Header.Get("CF-Connecting-IP")},
		{source: "true-client-ip", raw: c.Request.Header.Get("True-Client-IP")},
		{source: "x-client-ip", raw: c.Request.Header.Get("X-Client-IP")},
	}
	for part := range strings.SplitSeq(c.Request.Header.Get("X-Forwarded-For"), ",") {
		values = append(values, requestIPValue{source: "x-forwarded-for", raw: part})
	}
	values = append(values, parseForwardedFor(c.Request.Header.Get("Forwarded"))...)

	result := make([]RequestIPInfo, 0, len(values))
	indexByIP := make(map[string]int, len(values))
	for _, value := range values {
		if len(result) >= maxRequestIPCandidates {
			break
		}
		ip := NormalizeRequestIP(value.raw)
		if ip == "" {
			continue
		}
		if index, ok := indexByIP[ip]; ok {
			if !slices.Contains(result[index].Sources, value.source) {
				result[index].Sources = append(result[index].Sources, value.source)
			}
			continue
		}
		indexByIP[ip] = len(result)
		result = append(result, RequestIPInfo{IP: ip, Sources: []string{value.source}})
	}
	return result
}

// CollectExtraRequestIPs returns the IPs other than the one the log already
// records. It returns nil when every source resolves to the same address, so a
// plain direct request adds nothing to the log.
func CollectExtraRequestIPs(c *gin.Context, recordedIP string) []RequestIPInfo {
	recorded := NormalizeRequestIP(recordedIP)
	extras := make([]RequestIPInfo, 0, 4)
	for _, info := range CollectRequestIPs(c) {
		if info.IP == recorded {
			continue
		}
		extras = append(extras, info)
	}
	if len(extras) == 0 {
		return nil
	}
	return extras
}

// NormalizeRequestIP turns one IP occurrence into its canonical string form. It
// accepts IPv4, IPv4 with port, [IPv6]:port, bare IPv6, and the quoting some
// proxies add. It returns "" for anything that is not an address.
func NormalizeRequestIP(raw string) string {
	value := strings.Trim(strings.TrimSpace(raw), `"'`)
	if value == "" || strings.EqualFold(value, "unknown") || value == "_hidden" {
		return ""
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	} else if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		value = value[1 : len(value)-1]
	}
	if index := strings.LastIndex(value, "%"); index != -1 {
		value = value[:index]
	}
	ip := net.ParseIP(value)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// parseForwardedFor extracts the for= parameters of a RFC 7239 Forwarded header.
func parseForwardedFor(header string) []requestIPValue {
	if header == "" {
		return nil
	}
	values := make([]requestIPValue, 0, 4)
	for element := range strings.SplitSeq(header, ",") {
		for parameter := range strings.SplitSeq(element, ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if !ok || !strings.EqualFold(key, "for") {
				continue
			}
			values = append(values, requestIPValue{source: "forwarded", raw: value})
		}
	}
	return values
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

// FirstPublicForwardedIP returns the leftmost publicly routable address in a
// forwarding chain. The rightmost hops are the proxies that appended
// themselves and are usually private, so the first public address is the one a
// relay claims as its user. Any address in exclude (the recorded address) is
// skipped.
func FirstPublicForwardedIP(chain string, exclude ...string) string {
	for part := range strings.SplitSeq(chain, ",") {
		ip := NormalizeRequestIP(part)
		if ip == "" || !IsPublicIp(ip) || slices.Contains(exclude, ip) {
			continue
		}
		return ip
	}
	return ""
}

// RequestIpAddrs describes where a request came from. RelayIp is the address
// this server actually connected to, which for a reseller's traffic is the
// reseller's server. ForwardedIp is the first public address the request claims
// for its client, skipping the connecting peer and any local hop.
type RequestIpAddrs struct {
	ClientIp     string
	RelayIp      string
	ForwardedIp  string
	ForwardedFor string
}

// RequestIpAddrsOf reads the addressing of a request without deciding which
// address is authoritative; c.ClientIP() keeps doing that.
func RequestIpAddrsOf(c *gin.Context) RequestIpAddrs {
	if c == nil || c.Request == nil {
		return RequestIpAddrs{}
	}
	candidates := CollectRequestIPs(c)
	addrs := RequestIpAddrs{ClientIp: c.ClientIP()}
	for _, value := range candidates {
		if slices.Contains(value.Sources, "remote") {
			addrs.RelayIp = value.IP
			break
		}
	}
	addrs.ForwardedFor = strings.TrimSpace(c.Request.Header.Get("X-Forwarded-For"))
	// Skip the connecting peer only. When this server trusts the relay,
	// c.ClientIP() already resolved to the forwarded client and the two are
	// equal; when it does not, the peer is still the recorded address and the
	// client exists only in the chain.
	for _, value := range candidates {
		if value.IP == addrs.RelayIp || !IsPublicIp(value.IP) {
			continue
		}
		addrs.ForwardedIp = value.IP
		break
	}
	return addrs
}
