package controller

import (
	"encoding/base64"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupSecureCaptureTest(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousOptions := common.OptionMap
	model.DB, model.LOG_DB = db, db
	common.OptionMap = map[string]string{
		service.SecureContentLogEnabledOptionKey:   "true",
		service.SecureContentLogRetentionOptionKey: "24",
	}
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.OptionMap = previousOptions
	})
	require.NoError(t, model.MigratePromptContentLogs())
}

func TestSecureContentWriterTruncatesAndPassesThrough(t *testing.T) {
	setupSecureCaptureTest(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	base := c.Writer

	writer := &secureContentWriter{ResponseWriter: base, maxSize: 10}
	n, err := writer.Write([]byte("0123456789ABCDEF"))
	require.NoError(t, err)
	assert.Equal(t, 16, n)
	assert.Equal(t, "0123456789ABCDEF", recorder.Body.String())
	assert.Equal(t, "0123456789", string(writer.body))

	n, err = writer.WriteString("XY")
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, "0123456789ABCDEFXY", recorder.Body.String())
	// 缓冲区已满,不再缓存新写入。
	assert.Equal(t, "0123456789", string(writer.body))
}

func TestBeginSecureContentCaptureRespectsFormatAndOption(t *testing.T) {
	setupSecureCaptureTest(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	originalWriter := c.Writer
	capture := beginSecureContentCapture(c, types.RelayFormatOpenAI)
	require.NotNil(t, capture)
	assert.NotSame(t, originalWriter, c.Writer)

	// WebSocket 实时协议不做捕获。
	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.Nil(t, beginSecureContentCapture(c2, types.RelayFormatOpenAIRealtime))

	// 功能关闭时返回 nil。
	common.OptionMap = map[string]string{}
	defer func() { common.OptionMap = map[string]string{service.SecureContentLogEnabledOptionKey: "true"} }()
	c3, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.Nil(t, beginSecureContentCapture(c3, types.RelayFormatOpenAI))
}

func TestFinishSecureContentCaptureRecordsBothDirections(t *testing.T) {
	setupSecureCaptureTest(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	c.Request.Header.Set("X-Test-Header", "abc")
	c.Request.Header.Set("X-Multi", "one")
	c.Request.Header.Add("X-Multi", "two")
	c.Request.Header.Set("Authorization", "Bearer sk-secret")
	capture := beginSecureContentCapture(c, types.RelayFormatOpenAI)
	require.NotNil(t, capture)

	capture.requestText = `{"messages":[{"role":"user","content":"hello api"}]}`
	_, err := c.Writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi there\"}}]}\n\ndata: [DONE]\n\n"))
	require.NoError(t, err)

	finishSecureContentCapture(c, capture, &relaycommon.RelayInfo{
		TokenId: 5, OriginModelName: "gpt-test",
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 7},
	})

	entries, total, err := model.GetPromptContentLogs(model.PromptContentLogFilter{}, 0, 20)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	requests := 0
	responses := 0
	for _, entry := range entries {
		assert.Equal(t, 5, entry.TokenID)
		assert.Equal(t, 7, entry.ChannelID)
		assert.Equal(t, "gpt-test", entry.ModelName)
		if entry.Direction == model.PromptContentDirectionRequest {
			requests++
			assert.Contains(t, entry.Content, "hello api")
			// 请求头保存在 request 行，多值头合并成一个值，凭证类头不入库。
			assert.Contains(t, entry.Headers, `"x-test-header":"abc"`)
			assert.Contains(t, entry.Headers, `"x-multi":"one, two"`)
			assert.NotContains(t, entry.Headers, "authorization")
			assert.NotContains(t, entry.Headers, "sk-secret")
		} else {
			responses++
			assert.Equal(t, "hi there", string(entry.Content))
			assert.Empty(t, entry.Headers)
		}
	}
	assert.Equal(t, 1, requests)
	assert.Equal(t, 1, responses)
}

// TestDiscardFailedAttemptKeepsOnlyTheLastAttemptCapture covers a retried
// request: the failed attempt's response bytes are dropped, so the record keeps
// only the last attempt's answer and no extra row is written for the failure.
func TestDiscardFailedAttemptKeepsOnlyTheLastAttemptCapture(t *testing.T) {
	setupSecureCaptureTest(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	capture := beginSecureContentCapture(c, types.RelayFormatOpenAI)
	require.NotNil(t, capture)
	capture.requestText = "retry prompt"

	// 第一次尝试流出了一段错误内容后才失败，重试前要把它丢掉。
	_, err := c.Writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"upstream broke\"}}]}\n\n"))
	require.NoError(t, err)
	capture.discardFailedAttempt()
	_, err = c.Writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"final answer\"}}]}\n\ndata: [DONE]\n\n"))
	require.NoError(t, err)

	finishSecureContentCapture(c, capture, &relaycommon.RelayInfo{
		TokenId: 5, OriginModelName: "gpt-test",
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 9},
	})

	entries, total, err := model.GetPromptContentLogs(model.PromptContentLogFilter{}, 0, 20)
	require.NoError(t, err)
	// 只有请求与响应两条，失败尝试不单独留记录。
	require.Equal(t, int64(2), total)
	responses := 0
	for _, entry := range entries {
		if entry.Direction == model.PromptContentDirectionResponse {
			responses++
			assert.Equal(t, "final answer", string(entry.Content))
			assert.NotContains(t, entry.Content, "upstream broke")
		}
	}
	assert.Equal(t, 1, responses)

	// 客户端仍然收到了全部字节，包括失败尝试已经流出的部分。
	assert.Contains(t, recorder.Body.String(), "upstream broke")
	assert.Contains(t, recorder.Body.String(), "final answer")
}

// TestSecureContentWriterDiscardFreesBuffer proves a full buffer is released
// for the next attempt: without it, the retried response would not be captured
// at all.
func TestSecureContentWriterDiscardFreesBuffer(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writer := &secureContentWriter{ResponseWriter: c.Writer, maxSize: 10}
	_, err := writer.Write([]byte("0123456789ABCDEF"))
	require.NoError(t, err)
	assert.Equal(t, "0123456789", string(writer.body))

	writer.discard()
	_, err = writer.Write([]byte("last"))
	require.NoError(t, err)
	assert.Equal(t, "last", string(writer.body))
	assert.Equal(t, "0123456789ABCDEFlast", recorder.Body.String())
}

// TestDiscardFailedAttemptIsNilSafe covers requests without content capture.
func TestDiscardFailedAttemptIsNilSafe(t *testing.T) {
	var capture *secureContentCapture
	capture.discardFailedAttempt()
}

func TestFinishSecureContentCaptureSkipsEmptyResponse(t *testing.T) {
	setupSecureCaptureTest(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	capture := beginSecureContentCapture(c, types.RelayFormatClaude)
	require.NotNil(t, capture)
	capture.requestText = "user prompt"

	finishSecureContentCapture(c, capture, nil)

	entries, total, err := model.GetPromptContentLogs(model.PromptContentLogFilter{}, 0, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	assert.Equal(t, model.PromptContentDirectionRequest, entries[0].Direction)
	assert.Contains(t, entries[0].Content, "user prompt")

	// capture 为 nil 时是安全的 no-op。
	finishSecureContentCapture(c, nil, nil)
}

// TestImageResponseIsStoredEvenWithoutContentLogging proves the image capture
// is independent of the content-log switch: an image endpoint always keeps the
// generated image, and the image is not written into the content log body.
func TestImageResponseIsStoredEvenWithoutContentLogging(t *testing.T) {
	setupSecureCaptureTest(t)
	common.OptionMapRWMutex.Lock()
	common.OptionMap[service.SecureContentLogEnabledOptionKey] = "false"
	common.OptionMapRWMutex.Unlock()
	folder := t.TempDir()
	t.Setenv("GENERATED_IMAGE_FOLDER", folder)
	require.NoError(t, model.DB.AutoMigrate(&model.GeneratedImage{}))

	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 900)...)
	inline := base64.StdEncoding.EncodeToString(png)
	body := `{"created":1,"data":[{"b64_json":"` + inline + `"}]}`

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"prompt":"a red fox"}`))
	c.Set("token_name", "prod")
	c.Set(common.RequestIdKey, "req-capture-1")

	capture := beginSecureContentCapture(c, types.RelayFormatOpenAIImage)
	require.NotNil(t, capture)
	_, err := c.Writer.Write([]byte(body))
	require.NoError(t, err)

	finishSecureContentCapture(c, capture, &relaycommon.RelayInfo{
		TokenId:         3,
		OriginModelName: "gpt-image-2.6",
		ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: 6},
	})

	stored, total, err := model.ListGeneratedImages(model.GeneratedImageFilter{}, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, stored, 1)
	assert.Equal(t, "req-capture-1", stored[0].RequestId)
	assert.Equal(t, "prod", stored[0].TokenName)
	assert.Equal(t, "a red fox", string(stored[0].Prompt))
	assert.NotEmpty(t, stored[0].FilePath)

	written, err := os.ReadFile(filepath.Join(folder, stored[0].FilePath))
	require.NoError(t, err)
	assert.Equal(t, png, written)

	// The response itself must still reach the client unchanged.
	assert.Equal(t, body, recorder.Body.String())
}

// TestFinishSecureContentCaptureSurvivesRequestWithoutChannel covers a request
// that failed before a channel was chosen: RelayInfo carries no ChannelMeta, so
// reading the promoted ChannelId would panic and take the whole request down.
func TestFinishSecureContentCaptureSurvivesRequestWithoutChannel(t *testing.T) {
	setupSecureCaptureTest(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"prompt":"x"}`))
	capture := beginSecureContentCapture(c, types.RelayFormatOpenAIImage)
	require.NotNil(t, capture)
	require.NoError(t, model.DB.AutoMigrate(&model.GeneratedImage{}))

	finishSecureContentCapture(c, capture, &relaycommon.RelayInfo{TokenId: 3, OriginModelName: "gpt-image-2.6"})

	// The response is still what the client got, and nothing was stored.
	assert.Empty(t, recorder.Body.String())
	_, total, err := model.ListGeneratedImages(model.GeneratedImageFilter{}, 0, 10)
	require.NoError(t, err)
	assert.Zero(t, total)
}
