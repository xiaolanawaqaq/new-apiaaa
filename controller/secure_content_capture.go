package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// secureContentWriter 在不改变原始响应的前提下，把响应体复制一份到有限大小
// 的缓冲区，用于安全内容日志。缓冲区到达上限后不再缓存，原响应不受影响。
type secureContentWriter struct {
	gin.ResponseWriter
	body    []byte
	maxSize int
}

func (w *secureContentWriter) Write(b []byte) (int, error) {
	if remain := w.maxSize - len(w.body); remain > 0 {
		if remain >= len(b) {
			w.body = append(w.body, b...)
		} else {
			w.body = append(w.body, b[:remain]...)
		}
	}
	return w.ResponseWriter.Write(b)
}

func (w *secureContentWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

// discard 丢掉已缓存的响应字节，缓存上限不变。调用方用它把失败尝试的输出
// 从这条记录里摘掉：重试链路上只有最后一次尝试的内容值得保留，而且失败
// 尝试占满缓存后，最后成功那次的内容就没有位置了。
func (w *secureContentWriter) discard() {
	w.body = w.body[:0]
}

// Unwrap lets http.ResponseController reach the underlying writer so the
// streaming write deadline still applies through this wrapper.
func (w *secureContentWriter) Unwrap() http.ResponseWriter {
	if unwrapper, ok := w.ResponseWriter.(interface {
		Unwrap() http.ResponseWriter
	}); ok {
		return unwrapper.Unwrap()
	}
	return w.ResponseWriter
}

// secureContentCapture 保存一次 relay 请求的捕获状态：包装后的响应写入器、
// 请求正文文本，以及落库所需的调用方信息。
type secureContentCapture struct {
	writer      *secureContentWriter
	requestText string
	// requestHeaders 是请求头的 JSON 编码，已去掉凭证类请求头。
	requestHeaders string
	// rawBody 是原始请求体（JSON），仅在原始模式（训练数据）下采集。
	rawBody []byte
	rawMode bool
	params  service.SecureContentLogParams
	// captureContent 表示本次是否写入安全内容日志；captureImages 表示是否把
	// 响应里的图片存成生图记录。两者可以独立开启。
	captureContent bool
	captureImages  bool
}

// maxImageCaptureBytes 是生图响应需要缓存的字节上限。一张 1024x1024 的
// base64 图片约 1.5MB，批量出图会更大，因此比内容日志的上限高。
const maxImageCaptureBytes = 24 * 1024 * 1024

// captureBufferSize 返回本次请求需要缓存的最大响应字节数。原始模式要保留
// 完整响应体，因此使用更高的上限。
func captureBufferSize(rawMode bool) int {
	if rawMode {
		return model.MaxRawContentLogBytes
	}
	return model.PromptContentLogMaxBytes()
}

// beginSecureContentCapture 在 relay 入口包装 c.Writer。仅在安全内容日志开启
// 且非 WebSocket 实时协议时生效；返回 nil 表示本次请求不做捕获。
func beginSecureContentCapture(c *gin.Context, relayFormat types.RelayFormat) *secureContentCapture {
	if relayFormat == types.RelayFormatOpenAIRealtime {
		return nil
	}
	captureContent := service.SecureContentLogEnabled()
	// 生图接口的响应本身就是图片，始终捕获；其他协议仅在内容日志开启时顺带
	// 检查响应里是否带图（对话式生图模型会把图片链接放进正文）。
	captureImages := relayFormat == types.RelayFormatOpenAIImage || captureContent
	if !captureContent && !captureImages {
		return nil
	}
	rawMode := service.SecureContentLogRawMode()
	maxSize := captureBufferSize(rawMode)
	if captureImages && maxSize < maxImageCaptureBytes {
		maxSize = maxImageCaptureBytes
	}
	writer := &secureContentWriter{
		ResponseWriter: c.Writer,
		maxSize:        maxSize,
	}
	c.Writer = writer
	capture := &secureContentCapture{
		writer:         writer,
		rawMode:        rawMode,
		captureContent: captureContent,
		captureImages:  captureImages,
		params: service.SecureContentLogParams{
			UserID:    common.GetContextKeyInt(c, constant.ContextKeyUserId),
			Username:  common.GetContextKeyString(c, constant.ContextKeyUserName),
			RequestID: c.GetString(common.RequestIdKey),
		},
	}
	// 生图记录的提示词来自请求体，与内容日志开关无关。
	if rawMode || captureImages {
		capture.rawBody = readRawRequestBody(c)
	}
	if captureContent && c.Request != nil {
		capture.requestHeaders = encodeRequestHeaders(c.Request)
	}
	return capture
}

// encodeRequestHeaders 把值得保留的请求头编码成 JSON 对象。凭证类请求头
// （Authorization、Cookie、x-api-key 等）一律不写库，只看客户端配置。
// 编码失败时返回空串，只影响这条日志的头信息，不影响请求本身。
func encodeRequestHeaders(request *http.Request) string {
	if request == nil {
		return ""
	}
	headers := service.CaptureRequestHeaders(request)
	if len(headers) == 0 {
		return ""
	}
	encoded, err := common.Marshal(headers)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// readRawRequestBody 读取原始请求体。body storage 由中间件提前缓存，读取失败
// 不影响转发，只是本条日志缺少原始请求体。
func readRawRequestBody(c *gin.Context) []byte {
	if c == nil || c.Request == nil {
		return nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil || storage == nil {
		return nil
	}
	body, err := storage.Bytes()
	if err != nil || len(body) == 0 {
		return nil
	}
	if len(body) > model.MaxRawContentLogBytes {
		body = body[:model.MaxRawContentLogBytes]
	}
	return body
}

// discardFailedAttempt 在重试前调用，丢弃失败尝试已经写出的响应字节。内容
// 采集只记录最后一次尝试的响应，失败的尝试不单独留记录，也不把它的输出混进
// 最终那条记录。capture 为 nil 时是 no-op。
func (capture *secureContentCapture) discardFailedAttempt() {
	if capture == nil || capture.writer == nil {
		return
	}
	capture.writer.discard()
}

// finishSecureContentCapture 在响应完全写出后记录请求与响应内容，并把响应里
// 的图片存成生图记录。relayInfo 可能为 nil（请求在早期失败），此时仍记录已
// 捕获的请求文本与错误响应。
func finishSecureContentCapture(c *gin.Context, capture *secureContentCapture, relayInfo *relaycommon.RelayInfo) {
	if capture == nil {
		return
	}
	if relayInfo != nil {
		capture.params.TokenID = relayInfo.TokenId
		// ChannelId 来自内嵌的 *ChannelMeta：请求在选到渠道之前就失败时它是
		// nil，直接取会 panic。
		if relayInfo.ChannelMeta != nil {
			capture.params.ChannelID = relayInfo.ChannelId
		}
		capture.params.ModelName = relayInfo.OriginModelName
	}
	if c != nil && c.Request != nil && c.Request.URL != nil {
		capture.params.RequestPath = c.Request.URL.Path
	}

	// 生图接口的响应本身就是要展示的内容，先取图，再决定日志正文留什么。
	storedImages := 0
	if capture.captureImages {
		storedImages = storeResponseImages(c, capture, relayInfo)
	}

	if !capture.captureContent {
		return
	}

	capture.params.Direction = model.PromptContentDirectionRequest
	capture.params.Headers = capture.requestHeaders
	if capture.rawMode {
		capture.params.Content = string(capture.rawBody)
	} else {
		capture.params.Content = capture.requestText
	}
	if strings.TrimSpace(capture.params.Content) == "" {
		return
	}
	if err := service.RecordSecureContentLog(capture.params); err != nil {
		logger.LogWarn(c, "secure content log request record failed: "+err.Error())
	}

	capture.params.Direction = model.PromptContentDirectionResponse
	capture.params.Headers = ""
	if capture.rawMode {
		// 原始模式保留完整响应体（流式即原始 SSE 文本），便于后续解析成训练样本。
		capture.params.Content = string(capture.writer.body)
	} else {
		capture.params.Content = service.ExtractResponseText(string(capture.writer.body))
	}
	// 图片已经存成文件，正文里不再保留整段 base64，否则一条日志会有上百万字符。
	if storedImages > 0 {
		capture.params.Content = service.RedactInlineImages(capture.params.Content)
	}
	if strings.TrimSpace(capture.params.Content) == "" {
		return
	}
	if err := service.RecordSecureContentLog(capture.params); err != nil {
		logger.LogWarn(c, "secure content log response record failed: "+err.Error())
	}
}

// storeResponseImages 保存本次响应里的图片，返回保存的张数。
func storeResponseImages(c *gin.Context, capture *secureContentCapture, relayInfo *relaycommon.RelayInfo) int {
	images := service.ExtractImagesFromBody(capture.writer.body)
	if len(images) == 0 {
		return 0
	}
	prompt := service.ImagePromptText(capture.rawBody)
	if prompt == "" {
		prompt = capture.requestText
	}
	params := service.GeneratedImageParams{
		UserId:    capture.params.UserID,
		Username:  capture.params.Username,
		TokenId:   capture.params.TokenID,
		TokenName: c.GetString("token_name"),
		ChannelId: capture.params.ChannelID,
		ModelName: capture.params.ModelName,
		RequestId: capture.params.RequestID,
		Prompt:    prompt,
	}
	if err := service.StoreCapturedImages(params, images); err != nil {
		logger.LogWarn(c, "generated image record failed: "+err.Error())
		return 0
	}
	return len(images)
}
