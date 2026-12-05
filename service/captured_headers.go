package service

import (
	"net/http"
	"slices"
	"strings"
)

// maxCapturedHeaders bounds how many request headers one log records.
const maxCapturedHeaders = 32

// maxCapturedHeaderLength bounds the stored value of one header.
const maxCapturedHeaderLength = 512

// capturedHeaderSkip is the set of headers never recorded. They carry
// credentials or per-hop connection state that has no diagnostic value here and
// would put usable secrets into the log database.
var capturedHeaderSkip = map[string]struct{}{
	// Recorded on its own as the normalized client_agent and raw user_agent.
	"user-agent":                   {},
	"authorization":                {},
	"proxy-authorization":          {},
	"cookie":                       {},
	"set-cookie":                   {},
	"x-api-key":                    {},
	"api-key":                      {},
	"x-goog-api-key":               {},
	"openai-organization":          {},
	"openai-project":               {},
	"new-api-user":                 {},
	"x-new-api-user":               {},
	"forwarded-authorization":      {},
	"x-forwarded-authorization":    {},
	"anthropic-auth-token":         {},
	"x-auth-token":                 {},
	"x-goog-cloud-target-resource": {},
}

// capturedHeaderSensitive marks headers whose value is partially masked even
// though recording them helps identify the caller's setup.
var capturedHeaderSensitive = map[string]struct{}{
	"x-forwarded-for": {},
	"x-real-ip":       {},
}

// headerNameSet converts the request headers into a stable, lowercase list.
func headerNameSet(request *http.Request) []string {
	names := make([]string, 0, len(request.Header))
	for name := range request.Header {
		names = append(names, strings.ToLower(name))
	}
	// A deterministic order keeps consecutive captures of the same client
	// comparable instead of shuffling with Go's map iteration.
	slices.Sort(names)
	return names
}

// CaptureRequestHeaders records the request headers worth keeping. Credential
// headers are dropped; address headers keep only their first hop; values are
// truncated. The result is admin-only, so ordinary log viewers never see it.
func CaptureRequestHeaders(request *http.Request) map[string]string {
	if request == nil {
		return nil
	}
	headers := make(map[string]string, maxCapturedHeaders)
	stored := 0
	for _, name := range headerNameSet(request) {
		if stored >= maxCapturedHeaders {
			break
		}
		if _, skip := capturedHeaderSkip[name]; skip {
			continue
		}
		values := request.Header.Values(name)
		if len(values) == 0 {
			continue
		}
		value := strings.TrimSpace(strings.Join(values, ", "))
		if value == "" {
			continue
		}
		if _, sensitive := capturedHeaderSensitive[name]; sensitive {
			value = firstForwardedHop(value)
		}
		if len(value) > maxCapturedHeaderLength {
			value = truncateUTF8(value, maxCapturedHeaderLength)
		}
		headers[name] = value
		stored++
	}
	if len(headers) == 0 {
		return nil
	}
	return headers
}

// firstForwardedHop keeps the leftmost address of a forwarded chain, the
// address the caller claimed as its client.
func firstForwardedHop(value string) string {
	hop, _, _ := strings.Cut(value, ",")
	return strings.TrimSpace(hop)
}
