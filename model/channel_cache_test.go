package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testRetryChannel(id int, priority int64, weight uint) *Channel {
	return &Channel{
		Id:       id,
		Priority: &priority,
		Weight:   &weight,
	}
}

// useMemoryChannelCache publishes test data into the channel cache and restores
// the previous cache when the test ends.
func useMemoryChannelCache(t *testing.T, group2model2channelIds map[string]map[string][]int, channels map[int]*Channel) {
	t.Helper()
	previousEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true

	channelSyncLock.Lock()
	previousGroup2model2channels := group2model2channels
	previousChannelsIDM := channelsIDM
	previousAdvancedCustomConfig := channel2advancedCustomConfig
	group2model2channels = group2model2channelIds
	channelsIDM = channels
	channel2advancedCustomConfig = nil
	channelSyncLock.Unlock()

	t.Cleanup(func() {
		common.MemoryCacheEnabled = previousEnabled
		channelSyncLock.Lock()
		group2model2channels = previousGroup2model2channels
		channelsIDM = previousChannelsIDM
		channel2advancedCustomConfig = previousAdvancedCustomConfig
		channelSyncLock.Unlock()
	})
}

func TestGetRandomSatisfiedChannelRetryUsesEachChannelOnce(t *testing.T) {
	useMemoryChannelCache(t,
		map[string]map[string][]int{
			"default": {"gpt-retry-test": {1, 2, 3}},
		},
		map[int]*Channel{
			1: testRetryChannel(1, 0, 1),
			2: testRetryChannel(2, 0, 1),
			3: testRetryChannel(3, 0, 1),
		},
	)

	usedChannelIds := map[int]struct{}{}
	for retry := 0; retry < 3; retry++ {
		channel, err := GetRandomSatisfiedChannel("default", "gpt-retry-test", retry, nil, usedChannelIds)
		require.NoError(t, err)
		require.NotNil(t, channel)
		_, repeated := usedChannelIds[channel.Id]
		require.False(t, repeated, "channel #%d must not be retried", channel.Id)
		usedChannelIds[channel.Id] = struct{}{}
	}

	channel, err := GetRandomSatisfiedChannel("default", "gpt-retry-test", 3, nil, usedChannelIds)
	require.NoError(t, err)
	assert.Nil(t, channel, "retry must stop once every channel has been used")
}

func TestGetRandomSatisfiedChannelNeverRetriesSingleChannel(t *testing.T) {
	useMemoryChannelCache(t,
		map[string]map[string][]int{
			"default": {"gpt-single-test": {1}},
		},
		map[int]*Channel{
			1: testRetryChannel(1, 0, 1),
		},
	)

	channel, err := GetRandomSatisfiedChannel("default", "gpt-single-test", 0, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 1, channel.Id)

	channel, err = GetRandomSatisfiedChannel("default", "gpt-single-test", 1, nil, map[int]struct{}{1: {}})
	require.NoError(t, err)
	assert.Nil(t, channel, "the only channel was already used, so there is nothing to retry")
}

func TestGetRandomSatisfiedChannelRetryKeepsPriorityOrder(t *testing.T) {
	useMemoryChannelCache(t,
		map[string]map[string][]int{
			"default": {"gpt-priority-test": {1, 2, 3, 4}},
		},
		map[int]*Channel{
			1: testRetryChannel(1, 10, 1),
			2: testRetryChannel(2, 5, 1),
			3: testRetryChannel(3, 0, 1),
			4: testRetryChannel(4, 0, 1),
		},
	)

	// retry=1 仍对应第二个优先级层级：高优先级渠道用掉后往下走，
	// 不会因为剔除已用渠道而直接掉到最低优先级。
	channel, err := GetRandomSatisfiedChannel("default", "gpt-priority-test", 1, nil, map[int]struct{}{1: {}})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 2, channel.Id)

	// retry=2 对应用最低优先级层级，在未尝试过的渠道里按权重取一个。
	channel, err = GetRandomSatisfiedChannel("default", "gpt-priority-test", 2, nil, map[int]struct{}{1: {}, 2: {}})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Contains(t, []int{3, 4}, channel.Id)

	// 最低优先级还剩一个渠道，仍然可以被重试选中。
	channel, err = GetRandomSatisfiedChannel("default", "gpt-priority-test", 3, nil, map[int]struct{}{1: {}, 2: {}, 3: {}})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 4, channel.Id)

	// 所有优先级层级都尝试过之后停止重试。
	channel, err = GetRandomSatisfiedChannel("default", "gpt-priority-test", 4, nil, map[int]struct{}{1: {}, 2: {}, 3: {}, 4: {}})
	require.NoError(t, err)
	assert.Nil(t, channel)
}

func TestGetRandomSatisfiedChannelRetryReachesHigherPriorityLeftover(t *testing.T) {
	useMemoryChannelCache(t,
		map[string]map[string][]int{
			"default": {"gpt-leftover-test": {1, 2}},
		},
		map[int]*Channel{
			1: testRetryChannel(1, 10, 1),
			2: testRetryChannel(2, 0, 1),
		},
	)

	// retry=1 指向低优先级层级，它已经试过后回到还剩渠道的高优先级层级。
	channel, err := GetRandomSatisfiedChannel("default", "gpt-leftover-test", 1, nil, map[int]struct{}{2: {}})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 1, channel.Id)
}

func TestGetChannelRetryUsesEachChannelOnce(t *testing.T) {
	clearPreferredOwnerTables(t)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM abilities")
		DB.Exec("DELETE FROM channels")
	})
	originalMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCache })

	priority := int64(0)
	for channelId := 1; channelId <= 3; channelId++ {
		require.NoError(t, DB.Create(&Channel{
			Id:     channelId,
			Type:   1,
			Key:    fmt.Sprintf("retry-test-key-%d", channelId),
			Status: common.ChannelStatusEnabled,
			Name:   fmt.Sprintf("retry-test-channel-%d", channelId),
		}).Error)
		require.NoError(t, DB.Create(&Ability{
			Group:     "default",
			Model:     "gpt-db-retry-test",
			ChannelId: channelId,
			Enabled:   true,
			Priority:  &priority,
		}).Error)
	}

	usedChannelIds := map[int]struct{}{}
	for retry := 0; retry < 3; retry++ {
		channel, err := GetChannel("default", "gpt-db-retry-test", retry, nil, usedChannelIds)
		require.NoError(t, err)
		require.NotNil(t, channel)
		_, repeated := usedChannelIds[channel.Id]
		require.False(t, repeated, "channel #%d must not be retried", channel.Id)
		usedChannelIds[channel.Id] = struct{}{}
	}

	channel, err := GetChannel("default", "gpt-db-retry-test", 3, nil, usedChannelIds)
	require.NoError(t, err)
	assert.Nil(t, channel, "retry must stop once every channel has been used")
}

func TestGetChannelRetryKeepsPriorityOrder(t *testing.T) {
	clearPreferredOwnerTables(t)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM abilities")
		DB.Exec("DELETE FROM channels")
	})
	originalMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCache })

	for channelId, priority := range map[int]int64{1: 10, 2: 5, 3: 0} {
		priority := priority
		require.NoError(t, DB.Create(&Channel{
			Id:     channelId,
			Type:   1,
			Key:    fmt.Sprintf("priority-test-key-%d", channelId),
			Status: common.ChannelStatusEnabled,
			Name:   fmt.Sprintf("priority-test-channel-%d", channelId),
		}).Error)
		require.NoError(t, DB.Create(&Ability{
			Group:     "default",
			Model:     "gpt-db-priority-test",
			ChannelId: channelId,
			Enabled:   true,
			Priority:  &priority,
		}).Error)
	}

	channel, err := GetChannel("default", "gpt-db-priority-test", 1, nil, map[int]struct{}{1: {}})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 2, channel.Id)

	channel, err = GetChannel("default", "gpt-db-priority-test", 2, nil, map[int]struct{}{1: {}, 2: {}})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, 3, channel.Id)

	channel, err = GetChannel("default", "gpt-db-priority-test", 3, nil, map[int]struct{}{1: {}, 2: {}, 3: {}})
	require.NoError(t, err)
	assert.Nil(t, channel)
}
