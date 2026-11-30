package model

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// setupAssetTestDB runs on SQLite by default. Set TEST_ASSET_DIALECT to
// "mysql" or "postgres" (with TEST_MYSQL_DSN / TEST_POSTGRES_DSN pointing at a
// throwaway loopback instance) to run the same cases on that engine.
func setupAssetTestDB(t *testing.T) {
	t.Helper()
	previousDB := DB
	previousType := common.MainDatabaseType()
	dialect := os.Getenv("TEST_ASSET_DIALECT")
	var driver gorm.Dialector
	dbType := common.DatabaseTypeSQLite
	switch dialect {
	case "", "sqlite":
		driver = sqlite.Open(t.TempDir() + "/assets.db")
	case "mysql":
		driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
		dbType = common.DatabaseTypeMySQL
	case "postgres":
		driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
		dbType = common.DatabaseTypePostgreSQL
	default:
		t.Fatalf("unsupported TEST_ASSET_DIALECT %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	DB = db
	common.SetMainDatabaseType(dbType)
	tables := []any{&PlatformAsset{}, &PlatformAssetGroup{}, &UserAssetSetting{}}
	require.NoError(t, db.Migrator().DropTable(tables...))
	require.NoError(t, db.AutoMigrate(tables...))
	// A second AutoMigrate must be a no-op (no repeated ALTERs on restart).
	require.NoError(t, db.AutoMigrate(tables...))
	t.Cleanup(func() {
		_ = db.Migrator().DropTable(tables...)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		DB = previousDB
		common.SetMainDatabaseType(previousType)
	})
}

func insertAsset(t *testing.T, userID int, groupID string, sizeBytes int64) *PlatformAsset {
	t.Helper()
	asset := &PlatformAsset{
		LogicalID:      NewPlatformAssetID(PlatformAssetIDPrefix),
		UserID:         userID,
		LogicalGroupID: groupID,
		Name:           "asset",
		AssetType:      "Image",
		Status:         PlatformAssetStatusActive,
		SizeBytes:      sizeBytes,
		CreatedAt:      common.GetTimestamp(),
		UpdatedAt:      common.GetTimestamp(),
	}
	require.NoError(t, DB.Create(asset).Error)
	return asset
}

func TestReservePlatformAssetRejectsUploadsOverQuota(t *testing.T) {
	setupAssetTestDB(t)
	const quota = 1000

	first := &PlatformAsset{LogicalID: NewPlatformAssetID(PlatformAssetIDPrefix), UserID: 7, SizeBytes: 800}
	ok, err := ReservePlatformAsset(first, quota)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, PlatformAssetStatusUploading, first.Status)

	second := &PlatformAsset{LogicalID: NewPlatformAssetID(PlatformAssetIDPrefix), UserID: 7, SizeBytes: 300}
	ok, err = ReservePlatformAsset(second, quota)
	require.NoError(t, err)
	require.False(t, ok, "800 + 300 exceeds a 1000 byte quota")

	// The rejected reservation must not linger and eat the user's quota.
	used, err := GetUserAssetUsedBytes(7)
	require.NoError(t, err)
	require.Equal(t, int64(800), used)

	// Another user's quota is independent.
	other := &PlatformAsset{LogicalID: NewPlatformAssetID(PlatformAssetIDPrefix), UserID: 8, SizeBytes: 900}
	ok, err = ReservePlatformAsset(other, quota)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestUserAssetQuotaFallsBackToDefaultAndResets(t *testing.T) {
	setupAssetTestDB(t)
	original := setting.AssetDefaultQuotaMB
	setting.AssetDefaultQuotaMB = 100
	t.Cleanup(func() { setting.AssetDefaultQuotaMB = original })

	quota, overridden, err := GetUserAssetQuotaBytes(42)
	require.NoError(t, err)
	require.False(t, overridden)
	require.Equal(t, int64(100)*1024*1024, quota)

	require.NoError(t, SetUserAssetQuotaBytes(42, 5*1024*1024))
	quota, overridden, err = GetUserAssetQuotaBytes(42)
	require.NoError(t, err)
	require.True(t, overridden)
	require.Equal(t, int64(5*1024*1024), quota)

	require.NoError(t, SetUserAssetQuotaBytes(42, 8*1024*1024))
	quota, _, err = GetUserAssetQuotaBytes(42)
	require.NoError(t, err)
	require.Equal(t, int64(8*1024*1024), quota, "updates overwrite instead of inserting a duplicate")

	require.NoError(t, SetUserAssetQuotaBytes(42, -1))
	quota, overridden, err = GetUserAssetQuotaBytes(42)
	require.NoError(t, err)
	require.False(t, overridden)
	require.Equal(t, int64(100)*1024*1024, quota)
}

func TestPlatformAssetGroupLifecycle(t *testing.T) {
	setupAssetTestDB(t)

	group, err := FindOrCreatePlatformAssetGroup(1, "产品素材")
	require.NoError(t, err)
	require.NotEmpty(t, group.LogicalGroupID)

	again, err := FindOrCreatePlatformAssetGroup(1, "产品素材")
	require.NoError(t, err)
	require.Equal(t, group.LogicalGroupID, again.LogicalGroupID, "same name reuses the group")

	otherUser, err := FindOrCreatePlatformAssetGroup(2, "产品素材")
	require.NoError(t, err)
	require.NotEqual(t, group.LogicalGroupID, otherUser.LogicalGroupID, "groups are per user")

	asset := insertAsset(t, 1, group.LogicalGroupID, 10)
	require.ErrorIs(t, DeletePlatformAssetGroup(1, group.LogicalGroupID), ErrPlatformAssetGroupNotEmpty)

	// An emptied group can be deleted.
	require.NoError(t, DB.Model(&PlatformAsset{}).Where("id = ?", asset.ID).Update("logical_group_id", "").Error)
	require.NoError(t, DeletePlatformAssetGroup(1, group.LogicalGroupID))

	// "Organize" moves the assets out and removes the group in one call.
	second, err := FindOrCreatePlatformAssetGroup(1, "待整理")
	require.NoError(t, err)
	insertAsset(t, 1, second.LogicalGroupID, 10)
	moved, err := MovePlatformAssetGroupsToUngrouped(1, []string{second.LogicalGroupID})
	require.NoError(t, err)
	require.Equal(t, int64(1), moved)
	require.ErrorIs(t, DeletePlatformAssetGroup(1, second.LogicalGroupID), gorm.ErrRecordNotFound)

	items, total, ungrouped, err := ListPlatformAssetGroups(1, 0, 20)
	require.NoError(t, err)
	require.Equal(t, int64(0), total)
	require.Len(t, items, 0)
	require.Equal(t, int64(2), ungrouped, "both assets ended up ungrouped")
}

func TestMovePlatformAssetGroupsIgnoresOtherUsersGroups(t *testing.T) {
	setupAssetTestDB(t)

	mine, err := FindOrCreatePlatformAssetGroup(1, "mine")
	require.NoError(t, err)
	foreign, err := FindOrCreatePlatformAssetGroup(2, "foreign")
	require.NoError(t, err)
	insertAsset(t, 2, foreign.LogicalGroupID, 10)

	moved, err := MovePlatformAssetGroupsToUngrouped(1, []string{foreign.LogicalGroupID})
	require.NoError(t, err)
	require.Equal(t, int64(0), moved)

	stored, err := GetPlatformAssetGroup(2, foreign.LogicalGroupID)
	require.NoError(t, err)
	require.Equal(t, foreign.Name, stored.Name)

	var count int64
	require.NoError(t, DB.Model(&PlatformAsset{}).Where("logical_group_id = ?", mine.LogicalGroupID).Count(&count).Error)
	require.Equal(t, int64(0), count)
}

func TestListPlatformAssetsFiltersByGroupAndKeyword(t *testing.T) {
	setupAssetTestDB(t)

	group, err := FindOrCreatePlatformAssetGroup(3, "faces")
	require.NoError(t, err)
	grouped := insertAsset(t, 3, group.LogicalGroupID, 10)
	grouped.Name = "face_front.png"
	require.NoError(t, DB.Save(grouped).Error)
	insertAsset(t, 3, "", 10)
	insertAsset(t, 4, "", 10)

	all, total, err := ListPlatformAssets(3, "", false, "", 0, 20)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, all, 2)

	onlyGrouped, _, err := ListPlatformAssets(3, group.LogicalGroupID, false, "", 0, 20)
	require.NoError(t, err)
	require.Len(t, onlyGrouped, 1)
	require.Equal(t, "face_front.png", onlyGrouped[0].Name)

	ungrouped, _, err := ListPlatformAssets(3, "", true, "", 0, 20)
	require.NoError(t, err)
	require.Len(t, ungrouped, 1)
	require.Empty(t, ungrouped[0].LogicalGroupID)

	matched, total, err := ListPlatformAssets(3, "", false, "front", 0, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, matched, 1)

	// LIKE wildcards typed by the user are matched literally.
	_, none, err := ListPlatformAssets(3, "", false, "%", 0, 20)
	require.NoError(t, err)
	require.Equal(t, int64(0), none)
}

func insertAssetAt(t *testing.T, userID int, createdAt int64) *PlatformAsset {
	t.Helper()
	asset := insertAsset(t, userID, "", 10)
	require.NoError(t, DB.Model(&PlatformAsset{}).Where("id = ?", asset.ID).Update("created_at", createdAt).Error)
	asset.CreatedAt = createdAt
	return asset
}

func TestListExpiredPlatformAssetsHonoursGlobalAndPerUserRetention(t *testing.T) {
	setupAssetTestDB(t)
	const day = int64(86400)
	now := int64(1_800_000_000)

	// Global retention: 7 days. User 1 follows it; user 2 overrides to 30 days;
	// user 3 overrides to 0 (keep forever).
	require.NoError(t, SetUserAssetRetentionDays(2, 30))
	require.NoError(t, SetUserAssetRetentionDays(3, 0))

	expiredGlobal := insertAssetAt(t, 1, now-8*day)
	freshGlobal := insertAssetAt(t, 1, now-6*day)
	keptByLongerOverride := insertAssetAt(t, 2, now-8*day)
	expiredOverride := insertAssetAt(t, 2, now-31*day)
	keptForever := insertAssetAt(t, 3, now-365*day)

	expired, err := ListExpiredPlatformAssets(now, 7, 0, 100)
	require.NoError(t, err)
	ids := make([]int64, 0, len(expired))
	for _, asset := range expired {
		ids = append(ids, asset.ID)
	}
	assert.ElementsMatch(t, []int64{expiredGlobal.ID, expiredOverride.ID}, ids)
	assert.NotContains(t, ids, freshGlobal.ID)
	assert.NotContains(t, ids, keptByLongerOverride.ID)
	assert.NotContains(t, ids, keptForever.ID)

	// Global 0 means keep forever: only the per-user 30-day override expires.
	expired, err = ListExpiredPlatformAssets(now, 0, 0, 100)
	require.NoError(t, err)
	require.Len(t, expired, 1)
	assert.Equal(t, expiredOverride.ID, expired[0].ID)

	// The cursor resumes after the last processed id.
	expired, err = ListExpiredPlatformAssets(now, 7, expiredGlobal.ID, 100)
	require.NoError(t, err)
	require.Len(t, expired, 1)
	assert.Equal(t, expiredOverride.ID, expired[0].ID)
}

func TestUserAssetSettingOverridesResetIndependently(t *testing.T) {
	setupAssetTestDB(t)
	originalQuota, originalRetention := setting.AssetDefaultQuotaMB, setting.AssetRetentionDays
	setting.AssetDefaultQuotaMB, setting.AssetRetentionDays = 100, 7
	t.Cleanup(func() { setting.AssetDefaultQuotaMB, setting.AssetRetentionDays = originalQuota, originalRetention })

	require.NoError(t, SetUserAssetQuotaBytes(5, 1024))
	require.NoError(t, SetUserAssetRetentionDays(5, 30))

	// Resetting the quota keeps the retention override, and vice versa.
	require.NoError(t, SetUserAssetQuotaBytes(5, -1))
	quota, quotaOverridden, err := GetUserAssetQuotaBytes(5)
	require.NoError(t, err)
	assert.False(t, quotaOverridden)
	assert.Equal(t, int64(100)*1024*1024, quota)
	days, retentionOverridden, err := GetUserAssetRetentionDays(5)
	require.NoError(t, err)
	assert.True(t, retentionOverridden)
	assert.Equal(t, 30, days)

	require.NoError(t, SetUserAssetRetentionDays(5, -1))
	days, retentionOverridden, err = GetUserAssetRetentionDays(5)
	require.NoError(t, err)
	assert.False(t, retentionOverridden)
	assert.Equal(t, 7, days)

	// With both overrides cleared the row is gone.
	var count int64
	require.NoError(t, DB.Model(&UserAssetSetting{}).Where("user_id = ?", 5).Count(&count).Error)
	assert.Equal(t, int64(0), count)
}

func TestPlatformAssetExpiresAt(t *testing.T) {
	assert.Equal(t, int64(0), PlatformAssetExpiresAt(1000, 0), "0 days keeps forever")
	assert.Equal(t, int64(1000+3*86400), PlatformAssetExpiresAt(1000, 3))
}
