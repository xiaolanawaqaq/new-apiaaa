package common

import (
	"net"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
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
