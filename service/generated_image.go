package service

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// GeneratedImageRetentionOptionKey sets how many days a captured image is kept.
// Zero or an empty value keeps images until an administrator deletes them.
const GeneratedImageRetentionOptionKey = "GeneratedImageRetentionDays"

// maxCapturedImagesPerResponse bounds one response so a huge batch cannot
// create an unbounded number of files.
const maxCapturedImagesPerResponse = 16

// maxCapturedImageBytes bounds a single stored image.
const maxCapturedImageBytes = 24 * 1024 * 1024

// CapturedImage is one image found in a response body: either inline bytes or
// a link the upstream returned.
type CapturedImage struct {
	Data      []byte
	MimeType  string
	SourceUrl string
}

// GeneratedImageParams carries the caller details stored with each image.
type GeneratedImageParams struct {
	UserId    int
	Username  string
	TokenId   int
	TokenName string
	ChannelId int
	ModelName string
	RequestId string
	Prompt    string
	Now       time.Time
}

// GeneratedImageFolder is where captured images are written. It resolves the
// GENERATED_IMAGE_FOLDER environment variable against the working directory.
func GeneratedImageFolder() string {
	folder := strings.TrimSpace(os.Getenv("GENERATED_IMAGE_FOLDER"))
	if folder == "" {
		folder = "./generated-images"
	}
	return folder
}

// GeneratedImageRetentionDays reports the configured retention in days; zero
// means images are kept until deleted by hand.
func GeneratedImageRetentionDays() int {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[GeneratedImageRetentionOptionKey]
	common.OptionMapRWMutex.RUnlock()
	days, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || days < 0 {
		return 0
	}
	return days
}

// ExtractImagesFromBody finds the images in a response body. It understands a
// plain JSON body and an SSE body whose data lines carry JSON. A body cut short
// by the capture limit does not parse and yields no images, so a truncated
// image is never stored broken.
func ExtractImagesFromBody(body []byte) []CapturedImage {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	var images []CapturedImage
	if root, ok := decodeBodyJSON(body); ok {
		images = collectImages(root, images)
	}
	return images
}

func decodeBodyJSON(body []byte) (any, bool) {
	var root any
	if err := common.Unmarshal(body, &root); err == nil {
		return root, true
	}
	// A streamed body wraps each event as a "data:" line.
	var collected any
	for line := range strings.SplitSeq(string(body), "\n") {
		payload, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if !ok {
			continue
		}
		payload = strings.TrimSpace(payload)
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var event any
		if err := common.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}
		collected = event
	}
	return collected, collected != nil
}

// collectImages walks a decoded body and appends every image it finds. Inline
// data is decoded to bytes; links keep their URL.
func collectImages(node any, images []CapturedImage) []CapturedImage {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			if len(images) >= maxCapturedImagesPerResponse {
				return images
			}
			if text, ok := child.(string); ok {
				if image, ok := imageFromField(key, text); ok {
					images = append(images, image)
					continue
				}
				// 对话式生图模型把图片链接写在正文里，从文本中补抓。
				images = appendInlineImageLinks(text, images)
			}
			images = collectImages(child, images)
		}
	case []any:
		for _, child := range value {
			if len(images) >= maxCapturedImagesPerResponse {
				return images
			}
			images = collectImages(child, images)
		}
	}
	return images
}

// inlineImageLinkPattern matches an image link written in text, as chat models
// do with markdown images or bare URLs.
var inlineImageLinkPattern = regexp.MustCompile(`https?://[^\s"'<>()\[\]]+\.(?:png|jpe?g|webp|gif|bmp)(?:\?[^\s"'<>()\[\]]*)?`)

// inlineImagePayloadPattern matches an inline base64 image so it can be dropped
// from stored text, where it would bloat the row.
var inlineImagePayloadPattern = regexp.MustCompile(`data:image/[a-z+.-]+;base64,[A-Za-z0-9+/=]{512,}`)

// jsonBase64FieldPattern matches a base64 image carried by a JSON field.
var jsonBase64FieldPattern = regexp.MustCompile(`"(b64_json|base64|b64)"\s*:\s*"[A-Za-z0-9+/=]{512,}"`)

// appendInlineImageLinks adds the image links written in a text value.
func appendInlineImageLinks(text string, images []CapturedImage) []CapturedImage {
	if !strings.Contains(text, "http") {
		return images
	}
	for _, link := range inlineImageLinkPattern.FindAllString(text, -1) {
		if len(images) >= maxCapturedImagesPerResponse {
			return images
		}
		images = append(images, CapturedImage{SourceUrl: link})
	}
	return images
}

// RedactInlineImages removes inline base64 image payloads from stored text and
// marks where they were.
func RedactInlineImages(content string) string {
	content = jsonBase64FieldPattern.ReplaceAllString(content, `"$1":"[image stored separately]"`)
	return inlineImagePayloadPattern.ReplaceAllString(content, "data:image/[image stored separately]")
}

// imageFromField turns one JSON field into an image when its name and value
// look like an image payload.
func imageFromField(key, value string) (CapturedImage, bool) {
	lowerKey := strings.ToLower(key)
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return CapturedImage{}, false
	}
	isDataUrl := strings.HasPrefix(strings.ToLower(trimmed), "data:image/")
	switch {
	case isDataUrl:
		return decodeDataUrl(trimmed)
	case strings.Contains(lowerKey, "base64") || lowerKey == "b64_json" || lowerKey == "b64":
		data, mime, ok := decodeInlineImage(trimmed)
		if !ok {
			return CapturedImage{}, false
		}
		return CapturedImage{Data: data, MimeType: mime}, true
	case lowerKey == "url" || strings.HasSuffix(lowerKey, "_url") || strings.Contains(lowerKey, "imageurl"):
		if !looksLikeImageUrl(trimmed) {
			return CapturedImage{}, false
		}
		return CapturedImage{SourceUrl: trimmed}, true
	}
	return CapturedImage{}, false
}

func decodeDataUrl(value string) (CapturedImage, bool) {
	header, encoded, ok := strings.Cut(value, ",")
	if !ok || !strings.HasSuffix(header, ";base64") {
		return CapturedImage{}, false
	}
	mime := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return CapturedImage{}, false
	}
	if len(data) < 512 || len(data) > maxCapturedImageBytes {
		return CapturedImage{}, false
	}
	return CapturedImage{Data: data, MimeType: normalizeImageMime(mime, data)}, true
}

func decodeInlineImage(value string) ([]byte, string, bool) {
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(value)
	}
	if err != nil || len(data) < 512 || len(data) > maxCapturedImageBytes {
		return nil, "", false
	}
	mime := sniffImageMime(data)
	if mime == "" {
		return nil, "", false
	}
	return data, mime, true
}

func looksLikeImageUrl(value string) bool {
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return false
	}
	for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp"} {
		if strings.Contains(lower, suffix) {
			return true
		}
	}
	// Signed storage links often hide the extension behind query parameters.
	return strings.Contains(lower, "image") || strings.Contains(lower, "/o/") || strings.Contains(lower, "oss")
}

// sniffImageMime reads the file signature so the stored extension is right.
func sniffImageMime(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif"
	case len(data) > 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp"
	case bytes.HasPrefix(data, []byte("BM")):
		return "image/bmp"
	}
	return ""
}

func normalizeImageMime(mime string, data []byte) string {
	if sniffed := sniffImageMime(data); sniffed != "" {
		return sniffed
	}
	if strings.HasPrefix(mime, "image/") {
		return mime
	}
	return "image/png"
}

func imageExtension(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	}
	return ".png"
}

// ImagePromptText pulls the prompt out of a request body so the stored
// image shows what was asked for. It reads the usual single-prompt models and
// the message list of chat models.
func ImagePromptText(body []byte) string {
	var root any
	if err := common.Unmarshal(body, &root); err != nil {
		return ""
	}
	object, ok := root.(map[string]any)
	if !ok {
		return ""
	}
	if prompt, ok := object["prompt"].(string); ok && strings.TrimSpace(prompt) != "" {
		return strings.TrimSpace(prompt)
	}
	if messages, ok := object["messages"].([]any); ok {
		var texts []string
		for _, message := range messages {
			entry, ok := message.(map[string]any)
			if !ok {
				continue
			}
			if role, _ := entry["role"].(string); role != "user" {
				continue
			}
			if text, ok := entry["content"].(string); ok {
				texts = append(texts, text)
			}
		}
		if len(texts) > 0 {
			return strings.TrimSpace(strings.Join(texts, "\n"))
		}
	}
	return ""
}

// StoreCapturedImages writes the images of one response to the image folder and
// records their metadata. Files are written before the rows, and a row that
// fails to save removes the file it named.
func StoreCapturedImages(params GeneratedImageParams, images []CapturedImage) error {
	if len(images) == 0 {
		return nil
	}
	if params.Now.IsZero() {
		params.Now = time.Now()
	}
	retentionDays := GeneratedImageRetentionDays()
	rows := make([]*model.GeneratedImage, 0, len(images))
	folder := GeneratedImageFolder()
	for index, image := range images {
		row := &model.GeneratedImage{
			CreatedAt: params.Now.Unix(),
			UserId:    params.UserId,
			Username:  params.Username,
			TokenId:   params.TokenId,
			TokenName: params.TokenName,
			ChannelId: params.ChannelId,
			ModelName: params.ModelName,
			RequestId: params.RequestId,
			Prompt:    model.LongText(strings.TrimSpace(params.Prompt)),
			MimeType:  image.MimeType,
			SourceUrl: image.SourceUrl,
		}
		if retentionDays > 0 {
			row.ExpiresAt = params.Now.AddDate(0, 0, retentionDays).Unix()
		}
		if len(image.Data) > 0 {
			relative, written, err := writeCapturedImage(folder, params, index, image)
			if err != nil {
				common.SysError(common.LogText("generated image: failed to store file: %s", err.Error()))
				continue
			}
			row.FilePath = relative
			row.SizeBytes = written
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil
	}
	if err := model.CreateGeneratedImages(rows); err != nil {
		for _, row := range rows {
			removeCapturedImageFile(row.FilePath)
		}
		return err
	}
	return nil
}

// writeCapturedImage stores one inline image under the folder date and returns
// its path relative to the folder.
func writeCapturedImage(folder string, params GeneratedImageParams, index int, image CapturedImage) (string, int64, error) {
	dayFolder := params.Now.Format("2006-01-02")
	directory := filepath.Join(folder, dayFolder)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return "", 0, err
	}
	base := sanitizeFileName(params.RequestId)
	if base == "" {
		base = fmt.Sprintf("req-%d", params.Now.UnixNano())
	}
	name := fmt.Sprintf("%s-%d%s", base, index, imageExtension(image.MimeType))
	fullPath := filepath.Join(directory, name)
	if err := os.WriteFile(fullPath, image.Data, 0o640); err != nil {
		return "", 0, err
	}
	return filepath.Join(dayFolder, name), int64(len(image.Data)), nil
}

// CapturedImagePath resolves a stored file path inside the image folder.
func CapturedImagePath(relative string) string {
	return filepath.Join(GeneratedImageFolder(), filepath.Clean("/"+relative))
}

// DeleteCapturedImageFile removes a stored image file from disk.
func DeleteCapturedImageFile(relative string) {
	removeCapturedImageFile(relative)
}

func removeCapturedImageFile(relative string) {
	if strings.TrimSpace(relative) == "" {
		return
	}
	if err := os.Remove(CapturedImagePath(relative)); err != nil && !os.IsNotExist(err) {
		common.SysError(common.LogText("generated image: failed to remove %s: %s", relative, err.Error()))
	}
}

func sanitizeFileName(value string) string {
	var builder strings.Builder
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9', char == '-', char == '_':
			builder.WriteRune(char)
		}
	}
	return builder.String()
}

// CleanupGeneratedImages removes the images whose retention has passed.
func CleanupGeneratedImages(now int64, limit int) (int, error) {
	expired, err := model.DeleteExpiredGeneratedImages(now, limit)
	if err != nil {
		return 0, err
	}
	for _, image := range expired {
		removeCapturedImageFile(image.FilePath)
	}
	return len(expired), nil
}
