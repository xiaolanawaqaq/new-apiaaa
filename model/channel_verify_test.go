package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupChannelVerifyDB(t *testing.T) *gorm.DB {
	t.Helper()
	previous := DB
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&ChannelVerifyRecord{}))
	DB = database
	t.Cleanup(func() { DB = previous })
	return database
}

// TestLatestChannelVerifyRecordsKeepsNewestPerChannel is what the console reads:
// one row per channel, so an older failure cannot hide a later success.
func TestLatestChannelVerifyRecordsKeepsNewestPerChannel(t *testing.T) {
	setupChannelVerifyDB(t)
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 100, ChannelId: 1, ChannelName: "a", Result: ChannelVerifyResultInvalidKey,
	}))
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 200, ChannelId: 1, ChannelName: "a", Result: ChannelVerifyResultOk,
	}))
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 150, ChannelId: 2, ChannelName: "b", Result: ChannelVerifyResultTimeout,
	}))

	latest, err := LatestChannelVerifyRecords()
	require.NoError(t, err)
	require.Len(t, latest, 2)

	byChannel := map[int]*ChannelVerifyRecord{}
	for _, record := range latest {
		byChannel[record.ChannelId] = record
	}
	assert.Equal(t, ChannelVerifyResultOk, byChannel[1].Result, "the newest attempt of a channel wins")
	assert.Equal(t, ChannelVerifyResultTimeout, byChannel[2].Result)
}

func TestListChannelVerifyRecordsFilters(t *testing.T) {
	setupChannelVerifyDB(t)
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 100, ChannelId: 7, Result: ChannelVerifyResultInvalidKey, Message: "401",
	}))
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 200, ChannelId: 7, Result: ChannelVerifyResultOk,
	}))
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 300, ChannelId: 8, Result: ChannelVerifyResultInvalidKey, Message: "401",
	}))

	all, err := ListChannelVerifyRecords(ChannelVerifyFilter{})
	require.NoError(t, err)
	assert.Len(t, all, 3)
	assert.Equal(t, 300, int(all[0].CreatedAt), "newest first")

	broken, err := ListChannelVerifyRecords(ChannelVerifyFilter{Result: ChannelVerifyResultInvalidKey})
	require.NoError(t, err)
	assert.Len(t, broken, 2)

	oneChannel, err := ListChannelVerifyRecords(ChannelVerifyFilter{ChannelId: 7})
	require.NoError(t, err)
	assert.Len(t, oneChannel, 2)

	recent, err := ListChannelVerifyRecords(ChannelVerifyFilter{StartAt: 250})
	require.NoError(t, err)
	assert.Len(t, recent, 1)
	assert.EqualValues(t, 8, recent[0].ChannelId)
}

// TestDeleteChannelVerifyRecordsOlderThanKeepsRecentRows bounds the history
// table without dropping anything inside the retention window.
func TestDeleteChannelVerifyRecordsOlderThanKeepsRecentRows(t *testing.T) {
	setupChannelVerifyDB(t)
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 100, ChannelId: 1, Result: ChannelVerifyResultOk,
	}))
	require.NoError(t, CreateChannelVerifyRecord(&ChannelVerifyRecord{
		CreatedAt: 500, ChannelId: 2, Result: ChannelVerifyResultOk,
	}))

	removed, err := DeleteChannelVerifyRecordsOlderThan(300, 100)
	require.NoError(t, err)
	assert.EqualValues(t, 1, removed)

	remaining, err := ListChannelVerifyRecords(ChannelVerifyFilter{})
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	assert.EqualValues(t, 2, remaining[0].ChannelId)

	// Nothing left to delete is not an error.
	removed, err = DeleteChannelVerifyRecordsOlderThan(300, 100)
	require.NoError(t, err)
	assert.Zero(t, removed)
}
