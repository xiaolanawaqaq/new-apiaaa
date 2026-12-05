package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectClientAgent(t *testing.T) {
	tests := []struct {
		name        string
		userAgent   string
		wantName    string
		wantVersion string
	}{
		{name: "claude code", userAgent: "claude-cli/1.2.3 (external, cli)", wantName: "Claude Code", wantVersion: "1.2.3"},
		{name: "cursor", userAgent: "Cursor/0.48.7 (darwin arm64)", wantName: "Cursor", wantVersion: "0.48.7"},
		{name: "cline", userAgent: "Cline/3.4.0", wantName: "Cline", wantVersion: "3.4.0"},
		{name: "roo code", userAgent: "Roo-Code/2.1.0", wantName: "Roo Code", wantVersion: "2.1.0"},
		{name: "openai python sdk", userAgent: "OpenAI/Python 1.63.2", wantName: "OpenAI Python SDK", wantVersion: "1.63.2"},
		{name: "openai node sdk", userAgent: "openai-node/4.75.0", wantName: "OpenAI Node SDK", wantVersion: "4.75.0"},
		{name: "anthropic sdk", userAgent: "Anthropic/Python 0.45.0", wantName: "Anthropic Python SDK", wantVersion: "0.45.0"},
		{name: "curl", userAgent: "curl/8.7.1", wantName: "curl", wantVersion: "8.7.1"},
		{name: "go client", userAgent: "Go-http-client/1.1", wantName: "Go HTTP Client", wantVersion: "1.1"},
		{name: "codex cli", userAgent: "codex_cli_rs/0.20.0 (macos)", wantName: "Codex CLI", wantVersion: "0.20.0"},
		{name: "case insensitive", userAgent: "CURL/8.0.0", wantName: "curl", wantVersion: "8.0.0"},
		{name: "no version", userAgent: "PostmanRuntime", wantName: "Postman", wantVersion: ""},
		{name: "browser is not an agent", userAgent: "Mozilla/5.0 (Windows NT 10.0) Chrome/124.0", wantName: "", wantVersion: ""},
		{name: "empty", userAgent: "   ", wantName: "", wantVersion: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name, version := DetectClientAgent(test.userAgent)
			assert.Equal(t, test.wantName, name)
			assert.Equal(t, test.wantVersion, version)
		})
	}
}

func TestClientAgentLabel(t *testing.T) {
	assert.Equal(t, "Cline 3.4.0", ClientAgentLabel("Cline/3.4.0"))
	assert.Equal(t, "Postman", ClientAgentLabel("PostmanRuntime"))
	assert.Equal(t, "", ClientAgentLabel("Mozilla/5.0"))
	assert.Equal(t, "Claude Code 1.2.3", ClientAgentLabel("claude-cli/1.2.3"))
}

func TestAppendRelayLogAdminInfoRecordsClientAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("User-Agent", "Cursor/0.48.7")
	ctx.Request.Header.Set("Anthropic-Version", "2023-06-01")
	ctx.Request.Header.Set("Authorization", "Bearer sk-secret")

	other := model.NewLogOther()
	AppendRelayLogAdminInfo(ctx, nil, other)
	adminInfo, ok := other.Snapshot()["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Cursor 0.48.7", adminInfo["client_agent"])
	assert.Equal(t, "Cursor/0.48.7", adminInfo["user_agent"])
	// The protocol header identifies the caller's setup; the credential does not
	// reach the log.
	headers, ok := adminInfo["request_headers"].(map[string]string)
	require.True(t, ok)
	assert.Equal(t, "2023-06-01", headers["anthropic-version"])
	assert.NotContains(t, headers, "authorization")
	assert.NotContains(t, headers, "user-agent")
}

func TestAppendRelayLogAdminInfoKeepsUnknownUserAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("User-Agent", "SomeCustomClient/9.9")

	other := model.NewLogOther()
	AppendRelayLogAdminInfo(ctx, nil, other)
	adminInfo, ok := other.Snapshot()["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, adminInfo, "client_agent", "an unrecognized client has no normalized label")
	assert.Equal(t, "SomeCustomClient/9.9", adminInfo["user_agent"])
}

func TestAppendRelayLogAdminInfoTruncatesLongUserAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("User-Agent", strings.Repeat("a", clientAgentMaxUserAgentLength+100))

	other := model.NewLogOther()
	AppendRelayLogAdminInfo(ctx, nil, other)
	adminInfo, ok := other.Snapshot()["admin_info"].(map[string]any)
	require.True(t, ok)
	rawUserAgent, ok := adminInfo["user_agent"].(string)
	require.True(t, ok)
	assert.Len(t, rawUserAgent, clientAgentMaxUserAgentLength)
}

func TestAppendRelayLogAdminInfoOmitsMissingUserAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Del("User-Agent")

	other := model.NewLogOther()
	AppendRelayLogAdminInfo(ctx, nil, other)
	adminInfo, _ := other.Snapshot()["admin_info"].(map[string]any)
	assert.NotContains(t, adminInfo, "client_agent")
	assert.NotContains(t, adminInfo, "user_agent")
}

func TestCaptureRequestHeadersDropsCredentialsAndTruncates(t *testing.T) {
	request := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	request.Header.Set("Authorization", "Bearer sk-secret")
	request.Header.Set("X-Api-Key", "sk-other-secret")
	request.Header.Set("Cookie", "session=secret")
	request.Header.Set("Anthropic-Version", "2023-06-01")
	request.Header.Set("HTTP-Referer", "https://sillytavern.example")
	request.Header.Set("X-Title", "SillyTavern")
	request.Header.Set("OpenAI-Beta", "assistants=v2")
	request.Header.Set("X-Forwarded-For", "198.51.100.7, 203.0.113.10")
	request.Header.Set("X-Empty", "   ")
	request.Header.Set("X-Long", strings.Repeat("b", maxCapturedHeaderLength+100))

	headers := CaptureRequestHeaders(request)

	assert.NotContains(t, headers, "authorization")
	assert.NotContains(t, headers, "x-api-key")
	assert.NotContains(t, headers, "cookie")
	assert.NotContains(t, headers, "x-empty")
	assert.NotContains(t, headers, "user-agent", "recorded separately in user_agent")
	assert.Equal(t, "2023-06-01", headers["anthropic-version"])
	assert.Equal(t, "https://sillytavern.example", headers["http-referer"])
	assert.Equal(t, "SillyTavern", headers["x-title"])
	assert.Equal(t, "assistants=v2", headers["openai-beta"])
	assert.Equal(t, "198.51.100.7", headers["x-forwarded-for"])
	assert.Len(t, headers["x-long"], maxCapturedHeaderLength)
}

func TestCaptureRequestHeadersNilAndEmpty(t *testing.T) {
	assert.Nil(t, CaptureRequestHeaders(nil))
	request := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	request.Header.Set("Authorization", "Bearer sk-secret")
	assert.Nil(t, CaptureRequestHeaders(request))
}
