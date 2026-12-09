package service

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// fakeAssetStorage records uploads and prefix deletions; failPrefixes
// simulates OSS delete errors and failPut simulates an upload error.
type fakeAssetStorage struct {
	mu           sync.Mutex
	put          map[string][]byte
	deleted      []string
	failPrefixes map[string]bool
	failPut      bool
}

func (f *fakeAssetStorage) Put(_ context.Context, key string, body io.Reader, _ int64, _ string) error {
	if f.failPut {
		return errors.New("simulated OSS upload failure")
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.put == nil {
		f.put = map[string][]byte{}
	}
	f.put[key] = data
	return nil
}
func (f *fakeAssetStorage) PublicURL(key string) string { return "https://oss.test/" + key }
func (f *fakeAssetStorage) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://oss.test/presigned/" + key, nil
}
func (f *fakeAssetStorage) DeletePrefix(_ context.Context, prefix string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPrefixes[prefix] {
		return errors.New("simulated OSS failure")
	}
	f.deleted = append(f.deleted, prefix)
	return nil
}

func useFakeAssetStorage(t *testing.T) *fakeAssetStorage {
	t.Helper()
	previous := assetStorage
	fake := &fakeAssetStorage{failPrefixes: map[string]bool{}}
	assetStorage = fake
	t.Cleanup(func() { assetStorage = previous })
	return fake
}

func setupAssetCleanupDB(t *testing.T) {
	t.Helper()
	previousDB := model.DB
	previousType := common.MainDatabaseType()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/cleanup.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.PlatformAsset{}, &model.PlatformAssetGroup{}, &model.UserAssetSetting{}))
	model.DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetMainDatabaseType(previousType)
	})
}

func createCleanupAsset(t *testing.T, userID int, status string, createdAt int64) *model.PlatformAsset {
	t.Helper()
	asset := &model.PlatformAsset{
		LogicalID: model.NewPlatformAssetID(model.PlatformAssetIDPrefix),
		UserID:    userID,
		Name:      "a.png",
		AssetType: "Image",
		Status:    status,
		SizeBytes: 10,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	}
	require.NoError(t, model.DB.Create(asset).Error)
	return asset
}

func TestAssetObjectPrefixOnlyAcceptsOneAssetDirectory(t *testing.T) {
	prefix, err := assetObjectPrefix(8, "pa_0123456789abcdef01234567")
	require.NoError(t, err)
	assert.Equal(t, "assets/8/pa_0123456789abcdef01234567/", prefix)

	// Anything that could widen the prefix to other assets or users is refused.
	for _, logicalID := range []string{"", "pa_", "pa_*", "../7", "pa_abc/..", "pag_0123456789abcdef01234567", "pa_0123456789ABCDEF01234567"} {
		_, err := assetObjectPrefix(8, logicalID)
		assert.Error(t, err, logicalID)
	}
	_, err = assetObjectPrefix(0, "pa_0123456789abcdef01234567")
	assert.Error(t, err)
}

func TestCleanupPlatformAssetsDeletesExpiredAndStaleUploads(t *testing.T) {
	setupAssetCleanupDB(t)
	fake := useFakeAssetStorage(t)
	original := setting.AssetRetentionDays
	setting.AssetRetentionDays = 7
	t.Cleanup(func() { setting.AssetRetentionDays = original })

	const day = int64(86400)
	now := int64(1_800_000_000)
	expired := createCleanupAsset(t, 1, model.PlatformAssetStatusActive, now-8*day)
	fresh := createCleanupAsset(t, 1, model.PlatformAssetStatusActive, now-1*day)
	staleUpload := createCleanupAsset(t, 2, model.PlatformAssetStatusUploading, now-2*3600)
	activeUpload := createCleanupAsset(t, 2, model.PlatformAssetStatusUploading, now-60)

	summary, err := CleanupPlatformAssets(context.Background(), now)
	require.NoError(t, err)
	assert.Equal(t, 1, summary.ExpiredDeleted)
	assert.Equal(t, 1, summary.StaleUploadsDeleted)
	assert.Equal(t, 0, summary.Failed)

	var remaining []string
	require.NoError(t, model.DB.Model(&model.PlatformAsset{}).Order("id").Pluck("logical_id", &remaining).Error)
	assert.ElementsMatch(t, []string{fresh.LogicalID, activeUpload.LogicalID}, remaining)
	assert.ElementsMatch(t, []string{
		"assets/1/" + expired.LogicalID + "/",
		"assets/2/" + staleUpload.LogicalID + "/",
	}, fake.deleted)
}

func TestCleanupPlatformAssetsKeepsRowWhenStorageDeleteFails(t *testing.T) {
	setupAssetCleanupDB(t)
	fake := useFakeAssetStorage(t)
	original := setting.AssetRetentionDays
	setting.AssetRetentionDays = 1
	t.Cleanup(func() { setting.AssetRetentionDays = original })

	now := int64(1_800_000_000)
	failing := createCleanupAsset(t, 3, model.PlatformAssetStatusActive, now-10*86400)
	succeeding := createCleanupAsset(t, 3, model.PlatformAssetStatusActive, now-10*86400)
	fake.failPrefixes["assets/3/"+failing.LogicalID+"/"] = true

	summary, err := CleanupPlatformAssets(context.Background(), now)
	require.NoError(t, err)
	assert.Equal(t, 1, summary.ExpiredDeleted)
	assert.Equal(t, 1, summary.Failed)

	// The failed asset keeps its row so the next run retries; its public file
	// must never be orphaned without a record pointing at it.
	_, err = model.GetPlatformAsset(3, failing.LogicalID)
	require.NoError(t, err)
	_, err = model.GetPlatformAsset(3, succeeding.LogicalID)
	assert.True(t, errors.Is(err, gorm.ErrRecordNotFound))
	assert.True(t, strings.HasSuffix(fake.deleted[0], succeeding.LogicalID+"/"))
}
