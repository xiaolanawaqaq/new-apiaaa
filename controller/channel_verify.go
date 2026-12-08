package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// channelVerifyRunState keeps one scheduled or manual run from overlapping
// itself. A run is triggered by a button and by the task runner, so both paths
// share this guard.
type channelVerifyRunState struct {
	mu      sync.Mutex
	running bool
}

var channelVerifyRuns = &channelVerifyRunState{}

// ChannelVerifySummary reports the outcome of one run.
type ChannelVerifySummary struct {
	Total    int `json:"total"`
	Tested   int `json:"tested"`
	Verified int `json:"verified"`
	Failed   int `json:"failed"`
	Disabled int `json:"disabled"`
}

// verifySingleChannel tests one channel and stores the record. It returns the
// stored record; a channel that cannot be tested still produces one so the
// operator sees why.
func verifySingleChannel(ctx context.Context, channel *model.Channel, trigger string, allowDisable bool) *model.ChannelVerifyRecord {
	started := time.Now()
	record := &model.ChannelVerifyRecord{
		CreatedAt:   common.GetTimestamp(),
		ChannelId:   channel.Id,
		ChannelName: channel.Name,
		ChannelType: channel.Type,
		Trigger:     trigger,
	}
	// The probe model is the channel's own test model when set, otherwise the
	// first model it serves. testChannel resolves that the same way.
	probeModel := ""
	if channel.TestModel != nil {
		probeModel = strings.TrimSpace(*channel.TestModel)
	}
	if probeModel == "" {
		probeModel = firstChannelModel(channel)
	}
	record.ModelName = probeModel

	// A channel test bills and logs as a real user, so it needs one. The root
	// account owns the verification the same way the console's test button does.
	testUserID, err := resolveChannelTestUserID(nil)
	if err != nil {
		record.Result = model.ChannelVerifyResultError
		record.Message = err.Error()
		if storeErr := model.CreateChannelVerifyRecord(record); storeErr != nil {
			common.SysError(common.LogText("failed to store channel verify record: %s", storeErr.Error()))
		}
		return record
	}
	result := testChannel(ctx, channel, testUserID, "", "", shouldUseStreamForAutomaticChannelTest(channel))
	record.DurationMs = time.Since(started).Milliseconds()

	switch {
	case result.localErr != nil:
		// The relay reports some upstream answers as a local error whose text
		// carries the status, so the code is read from it as well.
		message := result.localErr.Error()
		statusCode := service.ChannelVerifyStatusCodeFromMessage(message)
		record.Result = service.ClassifyChannelVerifyError(statusCode, message)
		record.StatusCode = statusCode
		record.Message = common.LocalLogPreview(message)
	case result.newAPIError != nil:
		message := result.newAPIError.Error()
		statusCode := result.newAPIError.StatusCode
		if statusCode == 0 {
			statusCode = service.ChannelVerifyStatusCodeFromMessage(message)
		}
		record.Result = service.ClassifyChannelVerifyError(statusCode, message)
		record.StatusCode = statusCode
		record.Message = common.LocalLogPreview(message)
	default:
		record.Result = model.ChannelVerifyResultOk
	}

	// Only a rejected credential disables, and only when the operator asked for
	// it. Every other failure leaves the channel as it was.
	if allowDisable &&
		service.ChannelVerifyResultDisables(record.Result) &&
		channel.Status == common.ChannelStatusEnabled &&
		channel.GetAutoBan() {
		if service.DisableChannel(channelErrorOf(channel), "channel verification: "+service.ChannelVerifyResultLabel(record.Result)) {
			record.Disabled = true
		}
	}

	if err := model.CreateChannelVerifyRecord(record); err != nil {
		common.SysError(common.LogText("failed to store channel verify record: %s", err.Error()))
	}
	return record
}

// firstChannelModel returns the first model a channel lists, or "" when it
// serves none.
func firstChannelModel(channel *model.Channel) string {
	modelName, _, _ := strings.Cut(channel.Models, ",")
	return strings.TrimSpace(modelName)
}

func channelErrorOf(channel *model.Channel) (channelError types.ChannelError) {
	return *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, "", channel.GetAutoBan())
}

// runChannelVerify verifies every given channel with bounded concurrency and
// reports progress. Only one run executes at a time.
func runChannelVerify(ctx context.Context, channels []*model.Channel, trigger string, allowDisable bool, report func(processed, total int)) (ChannelVerifySummary, error) {
	summary := ChannelVerifySummary{Total: len(channels)}
	if len(channels) == 0 {
		return summary, nil
	}
	channelVerifyRuns.mu.Lock()
	if channelVerifyRuns.running {
		channelVerifyRuns.mu.Unlock()
		return summary, errors.New("a channel verification run is already in progress")
	}
	channelVerifyRuns.running = true
	channelVerifyRuns.mu.Unlock()
	defer func() {
		channelVerifyRuns.mu.Lock()
		channelVerifyRuns.running = false
		channelVerifyRuns.mu.Unlock()
	}()

	workers := min(service.ChannelVerifyConcurrency(), len(channels))
	jobs := make(chan *model.Channel)
	var mu sync.Mutex
	processed := 0
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for channel := range jobs {
				record := verifySingleChannel(ctx, channel, trigger, allowDisable)
				mu.Lock()
				summary.Tested++
				if record.Result == model.ChannelVerifyResultOk {
					summary.Verified++
				} else {
					summary.Failed++
				}
				if record.Disabled {
					summary.Disabled++
				}
				processed++
				if report != nil {
					report(processed, len(channels))
				}
				mu.Unlock()
			}
		})
	}
	for _, channel := range channels {
		if ctx.Err() != nil {
			break
		}
		jobs <- channel
	}
	close(jobs)
	group.Wait()
	return summary, nil
}

// verifiableChannels lists the channels worth verifying: every channel that is
// not deleted, newest first is unnecessary here, so id order keeps runs stable.
func verifiableChannels(all bool) ([]*model.Channel, error) {
	channels, err := model.GetAllChannels(0, 0, all, false)
	if err != nil {
		return nil, err
	}
	result := make([]*model.Channel, 0, len(channels))
	for _, channel := range channels {
		if channel == nil {
			continue
		}
		result = append(result, channel)
	}
	return result, nil
}

// StartChannelVerifyRun verifies every channel. The response returns before the
// run finishes; the results appear in the record list.
func StartChannelVerifyRun(c *gin.Context) {
	channels, err := verifiableChannels(true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	trigger := strings.TrimSpace(c.Query("trigger"))
	if trigger != "schedule" {
		trigger = "manual"
	}
	allowDisable := service.ChannelVerifyAutoDisable()
	go func() {
		if _, err := runChannelVerify(context.Background(), channels, trigger, allowDisable, nil); err != nil {
			common.SysError(common.LogText("channel verification run failed: %s", err.Error()))
		}
	}()
	common.ApiSuccess(c, gin.H{"started": true, "total": len(channels)})
}

// VerifyChannel verifies one channel synchronously and returns its record.
func VerifyChannel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	channel, err := model.GetChannelById(id, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "channel not found"})
		return
	}
	record := verifySingleChannel(c.Request.Context(), channel, "single", service.ChannelVerifyAutoDisable())
	common.ApiSuccess(c, record)
}

// GetChannelVerifyRecords returns the stored verification history.
func GetChannelVerifyRecords(c *gin.Context) {
	filter := model.ChannelVerifyFilter{
		Result: strings.TrimSpace(c.Query("result")),
	}
	if id, err := strconv.Atoi(c.Query("channel_id")); err == nil {
		filter.ChannelId = id
	}
	if hours, err := strconv.Atoi(c.Query("hours")); err == nil && hours > 0 {
		filter.StartAt = common.GetTimestamp() - int64(hours)*3600
	}
	if limit, err := strconv.Atoi(c.Query("limit")); err == nil {
		filter.Limit = limit
	}
	records, err := model.ListChannelVerifyRecords(filter)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"items": records})
}

// GetChannelVerifySummary lists the newest result of every channel together
// with per-result counts, which is what the console shows first.
func GetChannelVerifySummary(c *gin.Context) {
	records, err := model.LatestChannelVerifyRecords()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	counts := map[string]int{}
	for _, record := range records {
		counts[record.Result]++
	}
	common.ApiSuccess(c, gin.H{
		"items":  records,
		"counts": counts,
		"total":  len(records),
	})
}

// GetChannelVerifySettings returns the verification options.
func GetChannelVerifySettings(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"enabled":        service.ChannelVerifyEnabled(),
		"auto_disable":   service.ChannelVerifyAutoDisable(),
		"interval_hours": service.ChannelVerifyIntervalHours(),
		"concurrency":    service.ChannelVerifyConcurrency(),
		"running":        channelVerifyRuns.isRunning(),
	})
}

func (s *channelVerifyRunState) isRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// UpdateChannelVerifySettings stores the verification options.
func UpdateChannelVerifySettings(c *gin.Context) {
	var request struct {
		Enabled       *bool   `json:"enabled"`
		AutoDisable   *bool   `json:"auto_disable"`
		IntervalHours *string `json:"interval_hours"`
		Concurrency   *string `json:"concurrency"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if request.IntervalHours != nil {
		hours, ok := service.NormalizeChannelVerifyInterval(*request.IntervalHours)
		if !ok {
			common.ApiErrorT(c, "Verification interval must be between 1 and 720 hours")
			return
		}
		if err := model.UpdateOption(service.ChannelVerifyIntervalOptionKey, strconv.Itoa(hours)); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if request.Concurrency != nil {
		workers, ok := service.NormalizeChannelVerifyConcurrency(*request.Concurrency)
		if !ok {
			common.ApiErrorT(c, "Verification concurrency must be between 1 and 16")
			return
		}
		if err := model.UpdateOption(service.ChannelVerifyConcurrencyOptionKey, strconv.Itoa(workers)); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	for key, value := range map[string]*bool{
		service.ChannelVerifyEnabledOptionKey:     request.Enabled,
		service.ChannelVerifyAutoDisableOptionKey: request.AutoDisable,
	} {
		if value == nil {
			continue
		}
		stored := "false"
		if *value {
			stored = "true"
		}
		if err := model.UpdateOption(key, stored); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	GetChannelVerifySettings(c)
}
