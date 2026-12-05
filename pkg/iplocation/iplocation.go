// Package iplocation turns an IP address into a readable place such as
// "中国 湖北省 襄阳市 电信".
//
// The offline ip2region database embedded in the binary answers most IPv4
// addresses without any network call. When it has no answer — IPv6 addresses,
// private ranges and addresses the database does not know — the lookup can ask
// an online service instead, unless the operator turns that off. Online answers
// are cached in memory so one address is asked for once.
package iplocation

import (
	_ "embed"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

//go:embed ip2region_v4.xdb
var ipv4Database []byte

// InternalNetwork marks an address that belongs to a private or local network.
const InternalNetwork = "内网"

var (
	loadOnce sync.Once
	searcher *xdb.Searcher
)

func ipv4Searcher() *xdb.Searcher {
	loadOnce.Do(func() {
		// A buffer searcher reads only from memory, so one instance is safe for
		// concurrent lookups.
		s, err := xdb.NewWithBuffer(xdb.IPv4, ipv4Database)
		if err == nil {
			searcher = s
		}
	})
	return searcher
}

// Lookup returns the place of ip, or "" when it is unknown. Private and
// loopback addresses read "内网".
func Lookup(ip string) string {
	return resolve(ip, time.Now())
}

// resolve looks the address up offline first and asks the online service only
// when the offline answer is missing. now lets tests control cache expiry.
func resolve(ip string, now time.Time) string {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return ""
	}
	if parsed.IsLoopback() || parsed.IsPrivate() || parsed.IsLinkLocalUnicast() || parsed.IsUnspecified() {
		return InternalNetwork
	}
	if place := lookupOffline(parsed); place != "" {
		return place
	}
	if !OnlineEnabled() {
		return ""
	}
	return lookupOnlineCached(parsed.String(), now)
}

// lookupOffline reads the embedded IPv4 database.
func lookupOffline(parsed net.IP) string {
	v4 := parsed.To4()
	if v4 == nil {
		return ""
	}
	s := ipv4Searcher()
	if s == nil {
		return ""
	}
	region, err := s.Search(v4.String())
	if err != nil {
		return ""
	}
	return formatRegion(region)
}

// formatRegion turns "中国|湖北省|襄阳市|电信|CN" into "中国 湖北省 襄阳市 电信",
// dropping empty, "0" and repeated parts and the trailing country code.
func formatRegion(region string) string {
	parts := strings.Split(region, "|")
	if len(parts) >= 5 {
		parts = parts[:4]
	}
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || part == "0" || part == "Reserved" {
			continue
		}
		if len(kept) > 0 && kept[len(kept)-1] == part {
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, " ")
}
