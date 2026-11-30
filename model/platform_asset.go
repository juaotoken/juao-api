package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
)

const (
	PlatformAssetIDPrefix      = "pa_"
	PlatformAssetGroupIDPrefix = "pag_"

	PlatformAssetStatusUploading = "Uploading"
	PlatformAssetStatusActive    = "Active"

	PlatformAssetMaxGroupNameLength = 200
	PlatformAssetMaxNameLength      = 64
)

var ErrPlatformAssetGroupNotEmpty = errors.New("asset group is not empty")

// PlatformAsset is a user-owned media file stored in the platform OSS bucket.
// An empty LogicalGroupID means the asset is in the "Ungrouped" bucket.
type PlatformAsset struct {
	ID             int64  `json:"-" gorm:"primaryKey"`
	LogicalID      string `json:"logical_id" gorm:"type:varchar(64);uniqueIndex"`
	UserID         int    `json:"-" gorm:"index"`
	LogicalGroupID string `json:"logical_group_id" gorm:"type:varchar(64);index"`
	Name           string `json:"name" gorm:"type:varchar(255)"`
	AssetType      string `json:"asset_type" gorm:"type:varchar(16)"`
	ObjectKey      string `json:"-" gorm:"type:varchar(512)"`
	SourceURL      string `json:"source_url" gorm:"type:varchar(1024)"`
	ContentType    string `json:"content_type" gorm:"type:varchar(128)"`
	SizeBytes      int64  `json:"size_bytes" gorm:"bigint"`
	Status         string `json:"status" gorm:"type:varchar(16)"`
	CreatedAt      int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt      int64  `json:"updated_at" gorm:"bigint"`
}

type PlatformAssetGroup struct {
	ID             int64  `json:"-" gorm:"primaryKey"`
	LogicalGroupID string `json:"logical_group_id" gorm:"type:varchar(64);uniqueIndex"`
	UserID         int    `json:"-" gorm:"uniqueIndex:idx_platform_asset_groups_user_name,priority:1"`
	Name           string `json:"name" gorm:"type:varchar(200);uniqueIndex:idx_platform_asset_groups_user_name,priority:2"`
	CreatedAt      int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt      int64  `json:"updated_at" gorm:"bigint"`
}

// UserAssetSetting holds per-user overrides of the asset library defaults. A
// nil field follows the platform default (setting.AssetDefaultQuotaMB /
// setting.AssetRetentionDays); the row is removed once both are nil. The
// table keeps its original name from when it only stored the quota.
type UserAssetSetting struct {
	UserID        int    `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	QuotaBytes    *int64 `json:"quota_bytes" gorm:"bigint"`
	RetentionDays *int   `json:"retention_days"`
	UpdatedAt     int64  `json:"updated_at" gorm:"bigint"`
}

func (UserAssetSetting) TableName() string {
	return "user_asset_quota"
}

type PlatformAssetGroupSummary struct {
	LogicalGroupID string `json:"logical_group_id"`
	Name           string `json:"name"`
	AssetCount     int64  `json:"asset_count"`
	CreatedAt      int64  `json:"created_at"`
}

func NewPlatformAssetID(prefix string) string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	return prefix + hex.EncodeToString(buf)
}

func PlatformAssetDefaultQuotaBytes() int64 {
	return int64(max(setting.AssetDefaultQuotaMB, 0)) * 1024 * 1024
}

func getUserAssetSetting(userID int) (*UserAssetSetting, error) {
	var userSetting UserAssetSetting
	if err := DB.Where("user_id = ?", userID).Limit(1).Find(&userSetting).Error; err != nil {
		return nil, err
	}
	if userSetting.UserID == 0 {
		return nil, nil
	}
	return &userSetting, nil
}

// setUserAssetSettingField writes (value != nil) or clears (value == nil) one
// override column, deleting the row when no override is left.
func setUserAssetSettingField(userID int, column string, value any) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		now := common.GetTimestamp()
		result := tx.Model(&UserAssetSetting{}).Where("user_id = ?", userID).
			Updates(map[string]any{column: value, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			if value == nil {
				return nil
			}
			row := map[string]any{"user_id": userID, column: value, "updated_at": now}
			return tx.Model(&UserAssetSetting{}).Create(row).Error
		}
		return tx.Where("user_id = ? AND quota_bytes IS NULL AND retention_days IS NULL", userID).
			Delete(&UserAssetSetting{}).Error
	})
}

// GetUserAssetQuotaBytes returns the user's storage quota and whether it is a
// per-user override rather than the platform default.
func GetUserAssetQuotaBytes(userID int) (int64, bool, error) {
	userSetting, err := getUserAssetSetting(userID)
	if err != nil {
		return 0, false, err
	}
	if userSetting == nil || userSetting.QuotaBytes == nil {
		return PlatformAssetDefaultQuotaBytes(), false, nil
	}
	return *userSetting.QuotaBytes, true, nil
}

// SetUserAssetQuotaBytes stores a per-user override; a negative value resets
// the user to the platform default.
func SetUserAssetQuotaBytes(userID int, quotaBytes int64) error {
	if quotaBytes < 0 {
		return setUserAssetSettingField(userID, "quota_bytes", nil)
	}
	return setUserAssetSettingField(userID, "quota_bytes", quotaBytes)
}

// GetUserAssetRetentionDays returns how many days the user's assets are kept
// (0 = forever) and whether that is a per-user override.
func GetUserAssetRetentionDays(userID int) (int, bool, error) {
	userSetting, err := getUserAssetSetting(userID)
	if err != nil {
		return 0, false, err
	}
	if userSetting == nil || userSetting.RetentionDays == nil {
		return max(setting.AssetRetentionDays, 0), false, nil
	}
	return *userSetting.RetentionDays, true, nil
}

// SetUserAssetRetentionDays stores a per-user override (0 = keep forever); a
// negative value resets the user to the platform default.
func SetUserAssetRetentionDays(userID int, days int) error {
	if days < 0 {
		return setUserAssetSettingField(userID, "retention_days", nil)
	}
	return setUserAssetSettingField(userID, "retention_days", days)
}

// PlatformAssetExpiresAt is the Unix time an asset uploaded at createdAt is
// removed under a retention of days; 0 means it never expires.
func PlatformAssetExpiresAt(createdAt int64, days int) int64 {
	if days <= 0 {
		return 0
	}
	return createdAt + int64(days)*86400
}

// ListExpiredPlatformAssets returns active assets whose effective retention
// (per-user override, else globalDays) has elapsed at now, in id order after
// afterID. A retention of 0 never expires.
func ListExpiredPlatformAssets(now int64, globalDays int, afterID int64, limit int) ([]*PlatformAsset, error) {
	globalDays = max(globalDays, 0)
	assets := make([]*PlatformAsset, 0, limit)
	err := DB.Table("platform_assets AS a").
		Select("a.*").
		Joins("LEFT JOIN user_asset_quota AS s ON s.user_id = a.user_id").
		Where("a.status = ? AND a.id > ?", PlatformAssetStatusActive, afterID).
		Where("COALESCE(s.retention_days, ?) > 0", globalDays).
		Where("a.created_at + COALESCE(s.retention_days, ?) * 86400 <= ?", globalDays, now).
		Order("a.id").
		Limit(limit).
		Find(&assets).Error
	return assets, err
}

// ListStalePlatformAssetUploads returns reservations left in Uploading state
// before cutoff (e.g. the process died mid-upload); they still hold quota.
func ListStalePlatformAssetUploads(cutoff int64, afterID int64, limit int) ([]*PlatformAsset, error) {
	assets := make([]*PlatformAsset, 0, limit)
	err := DB.Where("status = ? AND created_at < ? AND id > ?", PlatformAssetStatusUploading, cutoff, afterID).
		Order("id").Limit(limit).Find(&assets).Error
	return assets, err
}

func GetUserAssetUsedBytes(userID int) (int64, error) {
	var used int64
	err := DB.Model(&PlatformAsset{}).Where("user_id = ?", userID).
		Select("COALESCE(SUM(size_bytes), 0)").Scan(&used).Error
	return used, err
}

// ReservePlatformAsset inserts the asset row first and only then checks the
// user's total, so two concurrent uploads cannot both slip under the quota:
// whichever check runs last sees both reservations. The row is removed again
// when the reservation would exceed the quota.
func ReservePlatformAsset(asset *PlatformAsset, quotaBytes int64) (bool, error) {
	now := common.GetTimestamp()
	asset.Status = PlatformAssetStatusUploading
	asset.CreatedAt = now
	asset.UpdatedAt = now
	if err := DB.Create(asset).Error; err != nil {
		return false, err
	}
	used, err := GetUserAssetUsedBytes(asset.UserID)
	if err == nil && used <= quotaBytes {
		return true, nil
	}
	if deleteErr := DB.Delete(&PlatformAsset{}, asset.ID).Error; deleteErr != nil && err == nil {
		err = deleteErr
	}
	return false, err
}

func ActivatePlatformAsset(id int64, objectKey, contentType, sourceURL string) error {
	return DB.Model(&PlatformAsset{}).Where("id = ?", id).Updates(map[string]any{
		"status":       PlatformAssetStatusActive,
		"object_key":   objectKey,
		"content_type": contentType,
		"source_url":   sourceURL,
		"updated_at":   common.GetTimestamp(),
	}).Error
}

func DeletePlatformAssetByID(id int64) error {
	return DB.Delete(&PlatformAsset{}, id).Error
}

func GetPlatformAsset(userID int, logicalID string) (*PlatformAsset, error) {
	var asset PlatformAsset
	err := DB.Where("user_id = ? AND logical_id = ?", userID, logicalID).First(&asset).Error
	if err != nil {
		return nil, err
	}
	return &asset, nil
}

// ListPlatformAssets lists the user's active assets, newest first. groupID
// filters by logical group; ungroupedOnly restricts to assets without one.
func ListPlatformAssets(userID int, groupID string, ungroupedOnly bool, keyword string, offset, limit int) ([]*PlatformAsset, int64, error) {
	query := DB.Model(&PlatformAsset{}).Where("user_id = ? AND status = ?", userID, PlatformAssetStatusActive)
	if ungroupedOnly {
		query = query.Where("logical_group_id = ?", "")
	} else if groupID != "" {
		query = query.Where("logical_group_id = ?", groupID)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword)
		query = query.Where("name LIKE ? ESCAPE '!'", "%"+escaped+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	assets := make([]*PlatformAsset, 0, limit)
	err := query.Order("id DESC").Offset(offset).Limit(limit).Find(&assets).Error
	return assets, total, err
}

func UpdatePlatformAsset(asset *PlatformAsset, updates map[string]any) error {
	updates["updated_at"] = common.GetTimestamp()
	return DB.Model(&PlatformAsset{}).Where("id = ? AND user_id = ?", asset.ID, asset.UserID).Updates(updates).Error
}

func GetPlatformAssetGroup(userID int, logicalGroupID string) (*PlatformAssetGroup, error) {
	var group PlatformAssetGroup
	err := DB.Where("user_id = ? AND logical_group_id = ?", userID, logicalGroupID).First(&group).Error
	if err != nil {
		return nil, err
	}
	return &group, nil
}

// FindOrCreatePlatformAssetGroup returns the user's group with this name,
// creating it when missing. A concurrent creator losing the unique-index
// race reads back the winner's row.
func FindOrCreatePlatformAssetGroup(userID int, name string) (*PlatformAssetGroup, error) {
	var group PlatformAssetGroup
	err := DB.Where("user_id = ? AND name = ?", userID, name).Limit(1).Find(&group).Error
	if err != nil || group.ID != 0 {
		return &group, err
	}
	now := common.GetTimestamp()
	group = PlatformAssetGroup{
		LogicalGroupID: NewPlatformAssetID(PlatformAssetGroupIDPrefix),
		UserID:         userID,
		Name:           name,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	createErr := DB.Create(&group).Error
	if createErr == nil {
		return &group, nil
	}
	var existing PlatformAssetGroup
	if err := DB.Where("user_id = ? AND name = ?", userID, name).First(&existing).Error; err != nil {
		return nil, createErr
	}
	return &existing, nil
}

// ListPlatformAssetGroups returns the user's groups ordered by asset count
// (largest first), plus the number of ungrouped assets.
func ListPlatformAssetGroups(userID int, offset, limit int) ([]PlatformAssetGroupSummary, int64, int64, error) {
	var total int64
	if err := DB.Model(&PlatformAssetGroup{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, 0, err
	}
	counts := DB.Model(&PlatformAsset{}).
		Select("logical_group_id, COUNT(*) AS asset_count").
		Where("user_id = ? AND status = ?", userID, PlatformAssetStatusActive).
		Group("logical_group_id")
	items := make([]PlatformAssetGroupSummary, 0, limit)
	err := DB.Table("platform_asset_groups AS g").
		Select("g.logical_group_id, g.name, COALESCE(c.asset_count, 0) AS asset_count, g.created_at").
		Joins("LEFT JOIN (?) AS c ON c.logical_group_id = g.logical_group_id", counts).
		Where("g.user_id = ?", userID).
		Order("asset_count DESC").Order("g.id DESC").
		Offset(offset).Limit(limit).
		Scan(&items).Error
	if err != nil {
		return nil, 0, 0, err
	}
	var ungrouped int64
	err = DB.Model(&PlatformAsset{}).
		Where("user_id = ? AND status = ? AND logical_group_id = ?", userID, PlatformAssetStatusActive, "").
		Count(&ungrouped).Error
	return items, total, ungrouped, err
}

// DeletePlatformAssetGroup removes an empty group owned by the user.
func DeletePlatformAssetGroup(userID int, logicalGroupID string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&PlatformAsset{}).
			Where("user_id = ? AND logical_group_id = ?", userID, logicalGroupID).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrPlatformAssetGroupNotEmpty
		}
		result := tx.Where("user_id = ? AND logical_group_id = ?", userID, logicalGroupID).Delete(&PlatformAssetGroup{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

// MovePlatformAssetGroupsToUngrouped moves every asset of the listed groups
// into "Ungrouped" and deletes those groups. Only the caller's groups are
// touched; unknown IDs are ignored. Returns the number of moved assets.
func MovePlatformAssetGroupsToUngrouped(userID int, logicalGroupIDs []string) (int64, error) {
	var moved int64
	err := DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&PlatformAsset{}).
			Where("user_id = ? AND logical_group_id IN ?", userID, logicalGroupIDs).
			Updates(map[string]any{"logical_group_id": "", "updated_at": common.GetTimestamp()})
		if result.Error != nil {
			return result.Error
		}
		moved = result.RowsAffected
		return tx.Where("user_id = ? AND logical_group_id IN ?", userID, logicalGroupIDs).
			Delete(&PlatformAssetGroup{}).Error
	})
	return moved, err
}

// GetPlatformAssetGroupNames maps the given logical group IDs to names.
func GetPlatformAssetGroupNames(userID int, logicalGroupIDs []string) (map[string]string, error) {
	names := make(map[string]string, len(logicalGroupIDs))
	if len(logicalGroupIDs) == 0 {
		return names, nil
	}
	var groups []PlatformAssetGroup
	err := DB.Where("user_id = ? AND logical_group_id IN ?", userID, logicalGroupIDs).Find(&groups).Error
	for _, group := range groups {
		names[group.LogicalGroupID] = group.Name
	}
	return names, err
}
