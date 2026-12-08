package model

import (
	"errors"

	"gorm.io/gorm"
)

// ChannelVerifyRecord is one key-verification attempt against a channel. The
// verifier sends a real request with the channel's own key, so a record states
// what the upstream answered rather than what the configuration claims.
type ChannelVerifyRecord struct {
	Id          int64  `json:"id" gorm:"primaryKey"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint;index:idx_channel_verify_created,priority:1"`
	ChannelId   int    `json:"channel_id" gorm:"index:idx_channel_verify_channel,priority:1"`
	ChannelName string `json:"channel_name" gorm:"type:varchar(128);default:''"`
	ChannelType int    `json:"channel_type" gorm:"default:0"`
	ModelName   string `json:"model_name" gorm:"type:varchar(128);default:''"`
	// Result is the classification: ok, invalid_key, forbidden, quota,
	// model_missing, upstream_error, timeout, unsupported, error.
	Result string `json:"result" gorm:"type:varchar(32);index:idx_channel_verify_result,priority:1"`
	// StatusCode is the upstream HTTP status when one was received.
	StatusCode int    `json:"status_code" gorm:"default:0"`
	Message    string `json:"message" gorm:"type:text"`
	DurationMs int64  `json:"duration_ms" gorm:"default:0"`
	// Trigger names what started this run: manual, schedule or single.
	Trigger string `json:"trigger" gorm:"type:varchar(16);default:''"`
	// Disabled reports whether this attempt disabled the channel.
	Disabled bool `json:"disabled" gorm:"default:false"`
}

func (ChannelVerifyRecord) TableName() string {
	return "channel_verify_records"
}

// ChannelVerifyResult classifies one verification attempt. Only InvalidKey and
// Forbidden mean the key itself is rejected; the rest describe a temporary or
// configuration problem and must never trigger an automatic disable.
const (
	ChannelVerifyResultOk            = "ok"
	ChannelVerifyResultInvalidKey    = "invalid_key"
	ChannelVerifyResultForbidden     = "forbidden"
	ChannelVerifyResultQuota         = "quota"
	ChannelVerifyResultModelMissing  = "model_missing"
	ChannelVerifyResultUpstreamError = "upstream_error"
	ChannelVerifyResultTimeout       = "timeout"
	ChannelVerifyResultUnsupported   = "unsupported"
	ChannelVerifyResultError         = "error"
)

// ChannelVerifyFilter narrows the record list.
type ChannelVerifyFilter struct {
	ChannelId int
	Result    string
	StartAt   int64
	Limit     int
}

// CreateChannelVerifyRecord stores one attempt.
func CreateChannelVerifyRecord(record *ChannelVerifyRecord) error {
	return DB.Create(record).Error
}

// ListChannelVerifyRecords returns records newest first.
func ListChannelVerifyRecords(filter ChannelVerifyFilter) ([]*ChannelVerifyRecord, error) {
	query := DB.Model(&ChannelVerifyRecord{})
	if filter.ChannelId > 0 {
		query = query.Where("channel_id = ?", filter.ChannelId)
	}
	if filter.Result != "" {
		query = query.Where("result = ?", filter.Result)
	}
	if filter.StartAt > 0 {
		query = query.Where("created_at >= ?", filter.StartAt)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []*ChannelVerifyRecord
	err := query.Order("id desc").Limit(limit).Find(&records).Error
	return records, err
}

// LatestChannelVerifyRecords returns the newest record of every channel. A
// channel that was never verified is absent rather than reported as unknown.
func LatestChannelVerifyRecords() ([]*ChannelVerifyRecord, error) {
	var records []*ChannelVerifyRecord
	err := DB.Where("id IN (?)",
		DB.Model(&ChannelVerifyRecord{}).Select("MAX(id)").Group("channel_id"),
	).Order("channel_id asc").Find(&records).Error
	return records, err
}

// GetChannelVerifyRecord loads one record by id.
func GetChannelVerifyRecord(id int64) (*ChannelVerifyRecord, error) {
	var record ChannelVerifyRecord
	err := DB.First(&record, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// DeleteChannelVerifyRecordsOlderThan removes history beyond the retention so
// the table cannot grow without bound.
func DeleteChannelVerifyRecordsOlderThan(before int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 1000
	}
	var ids []int64
	if err := DB.Model(&ChannelVerifyRecord{}).
		Where("created_at < ?", before).
		Order("id asc").
		Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	result := DB.Where("id IN ?", ids).Delete(&ChannelVerifyRecord{})
	return result.RowsAffected, result.Error
}
