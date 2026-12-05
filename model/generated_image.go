package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// GeneratedImage records one image a user produced through an image model.
// The image itself is kept as a file under the configured folder; a response
// that only carried a link keeps the link instead.
type GeneratedImage struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	CreatedAt int64  `json:"created_at" gorm:"bigint;index:idx_generated_image_created,priority:1"`
	UserId    int    `json:"user_id" gorm:"index"`
	Username  string `json:"username" gorm:"type:varchar(64);index;default:''"`
	TokenId   int    `json:"token_id" gorm:"index;default:0"`
	TokenName string `json:"token_name" gorm:"type:varchar(64);default:''"`
	ChannelId int    `json:"channel_id" gorm:"index;default:0"`
	ModelName string `json:"model_name" gorm:"type:varchar(128);index;default:''"`
	RequestId string `json:"request_id" gorm:"type:varchar(64);index;default:''"`
	// Prompt is the user prompt the image was made from, when it was captured.
	Prompt LongText `json:"prompt"`
	// FilePath is the stored file relative to the image folder, empty when the
	// image was only a link.
	FilePath  string `json:"-" gorm:"type:varchar(255);default:''"`
	SourceUrl string `json:"source_url" gorm:"type:varchar(1024);default:''"`
	MimeType  string `json:"mime_type" gorm:"type:varchar(32);default:''"`
	SizeBytes int64  `json:"size_bytes" gorm:"default:0"`
	// ExpiresAt is when the file is removed; 0 keeps it until the operator
	// deletes it.
	ExpiresAt int64 `json:"expires_at" gorm:"bigint;index:idx_generated_image_expires,priority:1;default:0"`
}

func (GeneratedImage) TableName() string {
	return "generated_images"
}

// GeneratedImageFilter narrows the image list.
type GeneratedImageFilter struct {
	UserId    int
	Username  string
	ModelName string
	StartAt   int64
	EndAt     int64
}

func buildGeneratedImageQuery(filter GeneratedImageFilter) *gorm.DB {
	query := DB.Model(&GeneratedImage{})
	if filter.UserId > 0 {
		query = query.Where("user_id = ?", filter.UserId)
	}
	if filter.Username != "" {
		query = query.Where("username = ?", filter.Username)
	}
	if filter.ModelName != "" {
		query = query.Where("model_name = ?", filter.ModelName)
	}
	if filter.StartAt > 0 {
		query = query.Where("created_at >= ?", filter.StartAt)
	}
	if filter.EndAt > 0 {
		query = query.Where("created_at <= ?", filter.EndAt)
	}
	return query
}

// ListGeneratedImages returns one page of images, newest first.
func ListGeneratedImages(filter GeneratedImageFilter, startIdx, num int) ([]*GeneratedImage, int64, error) {
	var total int64
	if err := buildGeneratedImageQuery(filter).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var images []*GeneratedImage
	if err := buildGeneratedImageQuery(filter).
		Order("id desc").
		Limit(num).
		Offset(startIdx).
		Find(&images).Error; err != nil {
		return nil, 0, err
	}
	return images, total, nil
}

// GetGeneratedImage loads one row by id.
func GetGeneratedImage(id int) (*GeneratedImage, error) {
	var image GeneratedImage
	err := DB.First(&image, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &image, nil
}

// ListGeneratedImagesByRequest returns the images made for one request.
func ListGeneratedImagesByRequest(requestId string) ([]*GeneratedImage, error) {
	if strings.TrimSpace(requestId) == "" {
		return nil, nil
	}
	var images []*GeneratedImage
	err := DB.Where("request_id = ?", requestId).Order("id asc").Find(&images).Error
	return images, err
}

// CreateGeneratedImages stores the metadata rows of one response.
func CreateGeneratedImages(images []*GeneratedImage) error {
	if len(images) == 0 {
		return nil
	}
	return DB.Create(&images).Error
}

// DeleteExpiredGeneratedImages removes the rows whose deadline has passed and
// returns them so their files can be deleted too.
func DeleteExpiredGeneratedImages(now int64, limit int) ([]*GeneratedImage, error) {
	var expired []*GeneratedImage
	err := DB.Where("expires_at > 0 AND expires_at <= ?", now).
		Order("id asc").
		Limit(limit).
		Find(&expired).Error
	if err != nil || len(expired) == 0 {
		return nil, err
	}
	ids := make([]int, 0, len(expired))
	for _, image := range expired {
		ids = append(ids, image.Id)
	}
	if err := DB.Where("id IN ?", ids).Delete(&GeneratedImage{}).Error; err != nil {
		return nil, err
	}
	return expired, nil
}

// DeleteGeneratedImageById removes one image row.
func DeleteGeneratedImageById(id int) error {
	return DB.Delete(&GeneratedImage{}, "id = ?", id).Error
}

// GetGeneratedImageStats summarizes stored images for the operator.
func GetGeneratedImageStats(now int64) (map[string]any, error) {
	var total int64
	if err := DB.Model(&GeneratedImage{}).Count(&total).Error; err != nil {
		return nil, err
	}
	var size struct {
		Sum int64
	}
	if err := DB.Model(&GeneratedImage{}).Select("COALESCE(SUM(size_bytes), 0) AS sum").Scan(&size).Error; err != nil {
		return nil, err
	}
	var withinRetention int64
	if now > 0 {
		if err := DB.Model(&GeneratedImage{}).Where("expires_at = 0 OR expires_at > ?", now).Count(&withinRetention).Error; err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"total":       total,
		"total_bytes": size.Sum,
		"folder":      common.GetEnvOrDefaultString("GENERATED_IMAGE_FOLDER", "./generated-images"),
	}, nil
}
