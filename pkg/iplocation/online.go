package iplocation

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// onlineEndpoint is the free ip-api.com JSON endpoint. It answers a single
// address without an API key, within a rate limit of 45 requests per minute.
const onlineEndpoint = "http://ip-api.com/json/"

// onlineTimeout bounds one lookup so a slow service cannot hold a log page.
const onlineTimeout = 2500 * time.Millisecond

// onlineCacheTTL keeps an answer long enough to avoid repeating a query for
// the same address across log pages.
const onlineCacheTTL = 6 * time.Hour

type onlineAnswer struct {
	place     string
	expiresAt time.Time
}

var (
	onlineCacheMu sync.RWMutex
	onlineCache   = make(map[string]onlineAnswer)
	// onlineInFlight collapses concurrent lookups of the same address.
	onlineInFlight sync.Map
)

// OnlineEnabled reports whether a missing offline answer may be looked up
// online. The operator can turn it off to keep every user IP on this host.
func OnlineEnabled() bool {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap["IpLocationOnlineEnabled"]
	common.OptionMapRWMutex.RUnlock()
	if raw == "" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(raw), "true")
}

func lookupOnlineCached(ip string, now time.Time) string {
	onlineCacheMu.RLock()
	cached, ok := onlineCache[ip]
	onlineCacheMu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		return cached.place
	}
	if _, busy := onlineInFlight.LoadOrStore(ip, struct{}{}); busy {
		// Another request is asking already; wait for its answer briefly.
		for range 20 {
			time.Sleep(50 * time.Millisecond)
			onlineCacheMu.RLock()
			answer, found := onlineCache[ip]
			onlineCacheMu.RUnlock()
			if found && now.Before(answer.expiresAt) {
				return answer.place
			}
		}
		return ""
	}
	defer onlineInFlight.Delete(ip)

	place := lookupOnline(ip)
	onlineCacheMu.Lock()
	if len(onlineCache) > 10000 {
		onlineCache = make(map[string]onlineAnswer)
	}
	onlineCache[ip] = onlineAnswer{place: place, expiresAt: now.Add(onlineCacheTTL)}
	onlineCacheMu.Unlock()
	return place
}

// lookupOnline asks ip-api.com for one address. Any failure yields "", so a
// log page still renders when the service is unreachable.
func lookupOnline(ip string) string {
	client := &http.Client{Timeout: onlineTimeout}
	response, err := client.Get(onlineEndpoint + ip + "?lang=zh-CN&fields=status,country,regionName,city,isp")
	if err != nil {
		return ""
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 8192))
	if err != nil {
		return ""
	}
	var answer struct {
		Status     string `json:"status"`
		Country    string `json:"country"`
		RegionName string `json:"regionName"`
		City       string `json:"city"`
		Isp        string `json:"isp"`
	}
	decoder := bytes.NewReader(body)
	if err := common.DecodeJson(decoder, &answer); err != nil {
		return ""
	}
	if !strings.EqualFold(answer.Status, "success") {
		return ""
	}
	return formatPlace(answer.Country, answer.RegionName, answer.City, answer.Isp)
}

// formatPlace joins the online answer parts, dropping empty and repeated ones.
func formatPlace(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if len(kept) > 0 && kept[len(kept)-1] == part {
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, " ")
}
