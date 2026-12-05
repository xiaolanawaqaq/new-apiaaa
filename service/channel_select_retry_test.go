package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newRetrySelectContext(t *testing.T) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "default")
	return ctx
}

func TestCacheGetRandomSatisfiedChannelRetriesOnlyUnusedChannels(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "retry-unused-model"
	createChannelSelectAutoGroupsChannel(t, db, 2201, "default", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2202, "default", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2203, "default", modelName)
	model.InitChannelCache()

	ctx := newRetrySelectContext(t)
	retry := 0
	param := &RetryParam{Ctx: ctx, TokenGroup: "default", ModelName: modelName, Retry: &retry}

	used := map[int]struct{}{}
	for attempt := 0; attempt < 3; attempt++ {
		channel, group, err := CacheGetRandomSatisfiedChannel(param)
		require.NoError(t, err)
		require.NotNil(t, channel)
		assert.Equal(t, "default", group)
		_, repeated := used[channel.Id]
		assert.False(t, repeated, "channel #%d must not be selected twice", channel.Id)
		used[channel.Id] = struct{}{}
		AppendUsedChannel(ctx, channel.Id)
		param.IncreaseRetry()
	}
	assert.Len(t, used, 3)

	channel, _, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	assert.Nil(t, channel, "every channel was used, so a retry has nothing left to request")
	assert.True(t, HasAttemptedChannel(ctx))
}

func TestCacheGetRandomSatisfiedChannelNeverRetriesSingleChannel(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "retry-single-model"
	createChannelSelectAutoGroupsChannel(t, db, 2211, "default", modelName)
	model.InitChannelCache()

	ctx := newRetrySelectContext(t)
	retry := 0
	param := &RetryParam{Ctx: ctx, TokenGroup: "default", ModelName: modelName, Retry: &retry}

	channel, _, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 2211, channel.Id)
	AppendUsedChannel(ctx, channel.Id)

	// RetryTimes=4 still cannot request the only channel a second time.
	for attempt := 1; attempt <= 4; attempt++ {
		param.IncreaseRetry()
		channel, _, err = CacheGetRandomSatisfiedChannel(param)
		require.NoError(t, err, "attempt %d", attempt)
		assert.Nil(t, channel, "attempt %d must not request the only channel again", attempt)
	}
}

func TestSelectChannelForRequestReportsExhaustedChannels(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "retry-exhausted-model"
	createChannelSelectAutoGroupsChannel(t, db, 2221, "default", modelName)
	model.InitChannelCache()

	ctx := newRetrySelectContext(t)
	AppendUsedChannel(ctx, 2221)

	retry := 1
	channel, _, selectErr := SelectChannelForRequest(ctx, modelName, &RetryParam{Ctx: ctx, TokenGroup: "default", ModelName: modelName, Retry: &retry})
	require.Nil(t, channel)
	require.NotNil(t, selectErr)
	assert.True(t, selectErr.Exhausted)
	assert.Empty(t, selectErr.MessageID, "the retry loop keeps the last upstream error instead")
}
