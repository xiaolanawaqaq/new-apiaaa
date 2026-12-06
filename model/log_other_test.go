package model

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogOtherScopesAndMerges(t *testing.T) {
	var other LogOther

	assert.True(t, other.SetPublic("request_path", "/v1/chat/completions"))
	other.MergePublic(map[string]any{
		"zero": 0,
	})
	assert.True(t, other.SetAdmin("use_channel", []string{"channel-a"}))
	other.MergeAdmin(map[string]any{
		"rejected": false,
	})
	assert.True(t, other.SetRoot("upstream_request_id", "upstream-private"))
	other.MergeRoot(map[string]any{
		"generation": 0,
	})
	assert.True(t, other.SetAudit("method", "POST"))
	other.MergeAudit(map[string]any{
		"success": false,
	})

	require.JSONEq(t, `{
		"request_path": "/v1/chat/completions",
		"zero": 0,
		"admin_info": {
			"use_channel": ["channel-a"],
			"rejected": false
		},
		"root_info": {
			"upstream_request_id": "upstream-private",
			"generation": 0
		},
		"audit_info": {
			"method": "POST",
			"success": false
		}
	}`, other.JSONString())
}

func TestLogOtherRejectsSensitivePublicFields(t *testing.T) {
	other := NewLogOther()

	for _, key := range []string{
		"admin_info",
		"root_info",
		"audit_info",
		"channel_id",
		"channel_name",
		"channel_type",
		"reject_reason",
	} {
		assert.False(t, other.SetPublic(key, "must-not-leak"), key)
	}
	other.MergePublic(map[string]any{
		"request_path": "/v1/responses",
		"channel_name": "still-must-not-leak",
		"admin_info":   map[string]any{"secret": true},
	})

	require.JSONEq(t, `{"request_path":"/v1/responses"}`, other.JSONString())
	require.JSONEq(t, `{}`, NewLogOther().JSONString())
}

func TestLogOtherJSONStringDoesNotMutateReceiver(t *testing.T) {
	other := NewLogOther()
	require.True(t, other.SetPublic("request_path", "/v1/chat/completions"))
	require.True(t, other.SetAdmin("rejected", false))

	before := other.Snapshot()
	first := other.JSONString()
	after := other.Snapshot()
	second := other.JSONString()

	require.Equal(t, before, after)
	require.Equal(t, first, second)
}

// TestRecordRequestIpAddrsKeepsRelayAndForwardedClient covers traffic that
// arrives through a reseller: the row must say which server connected and,
// through the forwarded chain, who was behind it.
func TestRecordRequestIpAddrsKeepsRelayAndForwardedClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name         string
		trusted      []string
		remoteAddr   string
		forwardedFor string
		// Absent keys stay nil, which is what an operator sees as "not recorded".
		wantRelay  any
		wantChain  any
		wantClient any
	}{
		{
			// The reseller is not trusted, so it is the recorded ip and its own
			// client only comes from the chain it forwarded.
			name:         "untrusted reseller",
			trusted:      []string{"192.0.2.1"},
			remoteAddr:   "203.0.113.10:4000",
			forwardedFor: "198.51.100.7, 203.0.113.10",
			wantChain:    "198.51.100.7, 203.0.113.10",
			wantClient:   "198.51.100.7",
		},
		{
			// A trusted reseller forwards the client's address, so that becomes
			// the recorded ip and the reseller is the extra hop.
			name:         "trusted reseller",
			trusted:      []string{"203.0.113.0/24"},
			remoteAddr:   "203.0.113.10:4000",
			forwardedFor: "198.51.100.7",
			wantRelay:    "203.0.113.10",
			wantChain:    "198.51.100.7",
		},
		{
			// The Docker gateway is trusted and forwards the real client; a local
			// proxy hop must not be reported as a relay.
			name:         "local proxy hop",
			trusted:      []string{"172.17.0.0/16"},
			remoteAddr:   "172.17.0.1:4000",
			forwardedFor: "198.51.100.7",
			wantChain:    "198.51.100.7",
		},
		{
			// The reseller appends its own private hop, and the trusted private
			// ranges must not turn that hop into the client.
			name:         "reseller chain with a private hop",
			trusted:      []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
			remoteAddr:   "82.157.178.5:4000",
			forwardedFor: "120.239.48.134, 10.0.0.6",
			wantChain:    "120.239.48.134, 10.0.0.6",
			wantClient:   "120.239.48.134",
		},
		{
			name:       "direct client",
			trusted:    []string{"192.0.2.1"},
			remoteAddr: "203.0.113.10:4000",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := gin.New()
			require.NoError(t, engine.SetTrustedProxies(tc.trusted))
			var other *LogOther
			engine.POST("/probe", func(c *gin.Context) {
				other = NewLogOther()
				recordRequestIpAddrs(c, other)
				c.Status(http.StatusNoContent)
			})
			request := httptest.NewRequest(http.MethodPost, "/probe", nil)
			request.RemoteAddr = tc.remoteAddr
			if tc.forwardedFor != "" {
				request.Header.Set("X-Forwarded-For", tc.forwardedFor)
			}
			engine.ServeHTTP(httptest.NewRecorder(), request)
			require.NotNil(t, other)

			adminInfo, _ := other.Snapshot()["admin_info"].(map[string]any)
			assert.Equal(t, tc.wantRelay, adminInfo[common.LogOtherUpstreamRelayIpKey])
			assert.Equal(t, tc.wantChain, adminInfo[common.LogOtherForwardedForKey])
			assert.Equal(t, tc.wantClient, adminInfo[common.LogOtherForwardedClientKey])
		})
	}
}

func TestFormatLogOtherBackfillsForwardedClientIP(t *testing.T) {
	legacy := `{"admin_info":{"forwarded_for":"120.239.48.134, 10.0.0.6"},"model_price":0}`
	require.JSONEq(t,
		`{"admin_info":{"forwarded_for":"120.239.48.134, 10.0.0.6","forwarded_client_ip":"120.239.48.134"},"model_price":0}`,
		formatLogOtherJSON(legacy, "82.157.178.5", logOtherVisibilityAdmin))

	// A row whose recorded ip already is the forwarded client gains nothing.
	unchanged := `{"admin_info":{"forwarded_for":"120.239.48.134, 10.0.0.6"}}`
	require.JSONEq(t, unchanged,
		formatLogOtherJSON(unchanged, "120.239.48.134", logOtherVisibilityAdmin))

	// Only public addresses count; a row with only local hops keeps saying
	// "not provided" instead of inventing a client.
	localOnly := `{"admin_info":{"forwarded_for":"10.0.0.6, 172.17.0.1"}}`
	require.JSONEq(t, localOnly,
		formatLogOtherJSON(localOnly, "82.157.178.5", logOtherVisibilityAdmin))

	// The user projection hides admin_info before the backfill matters.
	require.JSONEq(t, `{"model_price":0.25}`,
		formatLogOtherJSON(`{"admin_info":{"forwarded_for":"198.51.100.7"},"model_price":0.25}`, "203.0.113.10", logOtherVisibilityUser))
}

// TestFormatAdminLogsBackfillsRelayUserIPFromProductionRow feeds the exact row
// the console reads: it kept the forwarded chain but no client field, so the
// address has to be derived while formatting.
func TestFormatAdminLogsBackfillsRelayUserIPFromProductionRow(t *testing.T) {
	logs := []*Log{{
		Id: 22967,
		Ip: "82.157.178.5",
		Other: `{"admin_info":{"is_multi_key":true,"multi_key_index":0,` +
			`"forwarded_for":"120.239.48.134, 10.0.0.6",` +
			`"user_agent":"deepseek-harness/0.2.3"}}`,
	}}

	FormatAdminLogs(logs)

	values, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	adminInfo, ok := values["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "120.239.48.134", adminInfo[common.LogOtherForwardedClientKey])
	assert.Equal(t, "120.239.48.134, 10.0.0.6", adminInfo[common.LogOtherForwardedForKey])
}
