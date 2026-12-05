package service

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// tinyPNG is a 1x1 PNG padded past the smallest accepted image size.
func tinyPNG() []byte {
	data := []byte("\x89PNG\r\n\x1a\n")
	rest := make([]byte, 900)
	for i := range rest {
		rest[i] = byte(i % 251)
	}
	return append(data, rest...)
}

func setupGeneratedImageDB(t *testing.T) {
	t.Helper()
	previous := model.DB
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.GeneratedImage{}))
	model.DB = database
	t.Cleanup(func() { model.DB = previous })
}

func TestExtractImagesFromBody(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString(tinyPNG())

	inline := `{"created":1,"data":[{"b64_json":"` + encoded + `"}]}`
	images := ExtractImagesFromBody([]byte(inline))
	require.Len(t, images, 1)
	assert.Equal(t, "image/png", images[0].MimeType)
	assert.NotEmpty(t, images[0].Data)

	links := `{"data":[{"url":"https://cdn.example.com/a/b.png?sig=1"}]}`
	images = ExtractImagesFromBody([]byte(links))
	require.Len(t, images, 1)
	assert.Equal(t, "https://cdn.example.com/a/b.png?sig=1", images[0].SourceUrl)

	// A chat model writes the link into the message text.
	chat := `{"choices":[{"message":{"content":"done ![img](https://cdn.example.com/x.webp)"}}]}`
	images = ExtractImagesFromBody([]byte(chat))
	require.Len(t, images, 1)
	assert.Equal(t, "https://cdn.example.com/x.webp", images[0].SourceUrl)

	// A body cut short by the capture limit must not produce a broken image.
	truncated := inline[:len(inline)-200]
	assert.Empty(t, ExtractImagesFromBody([]byte(truncated)))

	assert.Empty(t, ExtractImagesFromBody([]byte(`{"data":[{"revised_prompt":"a cat"}]}`)))
}

func TestImagePromptText(t *testing.T) {
	assert.Equal(t, "a red fox", ImagePromptText([]byte(`{"prompt":"a red fox","n":1}`)))
	assert.Equal(t, "draw a cat", ImagePromptText([]byte(`{"messages":[{"role":"system","content":"rules"},{"role":"user","content":"draw a cat"}]}`)))
	assert.Equal(t, "", ImagePromptText([]byte(`{"n":2}`)))
}

func TestRedactInlineImages(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString(tinyPNG())
	content := `{"data":[{"b64_json":"` + encoded + `"}]}`
	redacted := RedactInlineImages(content)
	assert.NotContains(t, redacted, encoded[:100])
	assert.Contains(t, redacted, "image stored separately")
	assert.Equal(t, `{"data":[{"url":"https://a/b.png"}]}`, RedactInlineImages(`{"data":[{"url":"https://a/b.png"}]}`))
}

func TestStoreCapturedImagesWritesFilesAndRows(t *testing.T) {
	setupGeneratedImageDB(t)
	folder := t.TempDir()
	t.Setenv("GENERATED_IMAGE_FOLDER", folder)
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	common.OptionMap[GeneratedImageRetentionOptionKey] = "7"
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		delete(common.OptionMap, GeneratedImageRetentionOptionKey)
		common.OptionMapRWMutex.Unlock()
	})

	now := time.Now()
	params := GeneratedImageParams{
		UserId: 7, Username: "alice", TokenId: 3, TokenName: "prod",
		ChannelId: 6, ModelName: "gpt-image-2.6", RequestId: "req-1",
		Prompt: "a cat", Now: now,
	}
	images := []CapturedImage{
		{Data: tinyPNG(), MimeType: "image/png"},
		{SourceUrl: "https://cdn.example.com/a.png"},
	}
	require.NoError(t, StoreCapturedImages(params, images))

	stored, total, err := model.ListGeneratedImages(model.GeneratedImageFilter{}, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, stored, 2)

	inline := stored[1]
	assert.Equal(t, "alice", inline.Username)
	assert.Equal(t, "a cat", string(inline.Prompt))
	assert.Equal(t, "gpt-image-2.6", inline.ModelName)
	assert.NotEmpty(t, inline.FilePath)
	assert.Greater(t, inline.SizeBytes, int64(512))
	assert.Equal(t, now.AddDate(0, 0, 7).Unix(), inline.ExpiresAt)

	written, err := os.ReadFile(CapturedImagePath(inline.FilePath))
	require.NoError(t, err)
	assert.Equal(t, tinyPNG(), written)

	assert.Equal(t, "", stored[0].FilePath)
	assert.Equal(t, "https://cdn.example.com/a.png", stored[0].SourceUrl)

	// The stored file is what the file route serves; removing the row cleans up.
	require.NoError(t, model.DeleteGeneratedImageById(inline.Id))
	DeleteCapturedImageFile(inline.FilePath)
	_, err = os.Stat(filepath.Join(folder, inline.FilePath))
	assert.True(t, os.IsNotExist(err))

	byRequest, err := model.ListGeneratedImagesByRequest("req-1")
	require.NoError(t, err)
	assert.Len(t, byRequest, 1)
}

func TestCleanupGeneratedImagesRemovesExpiredFilesOnly(t *testing.T) {
	setupGeneratedImageDB(t)
	folder := t.TempDir()
	t.Setenv("GENERATED_IMAGE_FOLDER", folder)

	now := time.Now()
	require.NoError(t, StoreCapturedImages(GeneratedImageParams{
		UserId: 1, RequestId: "expired", Now: now.AddDate(0, 0, -30),
	}, []CapturedImage{{Data: tinyPNG(), MimeType: "image/png"}}))
	require.NoError(t, StoreCapturedImages(GeneratedImageParams{
		UserId: 1, RequestId: "kept", Now: now,
	}, []CapturedImage{{Data: tinyPNG(), MimeType: "image/png"}}))

	// With no retention configured nothing expires.
	removed, err := CleanupGeneratedImages(now.AddDate(0, 0, 365).Unix(), 100)
	require.NoError(t, err)
	assert.Zero(t, removed)

	stale, _, err := model.ListGeneratedImages(model.GeneratedImageFilter{}, 0, 10)
	require.NoError(t, err)
	require.Len(t, stale, 2)
	require.NoError(t, model.DB.Model(&model.GeneratedImage{}).
		Where("request_id = ?", "expired").
		Update("expires_at", now.Add(-time.Hour).Unix()).Error)

	removed, err = CleanupGeneratedImages(now.Unix(), 100)
	require.NoError(t, err)
	assert.Equal(t, 1, removed)

	remaining, _, err := model.ListGeneratedImages(model.GeneratedImageFilter{}, 0, 10)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	assert.Equal(t, "kept", remaining[0].RequestId)
	for _, image := range stale {
		if image.RequestId != "expired" {
			continue
		}
		_, statErr := os.Stat(filepath.Join(folder, image.FilePath))
		assert.True(t, os.IsNotExist(statErr))
	}
}
