package service

import (
	"context"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
)

const (
	assetCleanupBatchSize = 100
	// assetCleanupMaxPerRun caps one run so a large backlog (e.g. right after
	// retention is first switched on) is drained over several hourly runs
	// instead of holding the task lease for a long time.
	assetCleanupMaxPerRun = 2000
	// assetStaleUploadSeconds is how long an Uploading reservation may live
	// before it is treated as abandoned and its quota released.
	assetStaleUploadSeconds = 3600
)

// AssetCleanupSummary is recorded on each asset_retention system task row.
type AssetCleanupSummary struct {
	RetentionDays       int `json:"retention_days"`
	ExpiredDeleted      int `json:"expired_deleted"`
	StaleUploadsDeleted int `json:"stale_uploads_deleted"`
	Failed              int `json:"failed"`
}

// CleanupPlatformAssets deletes assets past their retention and abandoned
// upload reservations. Files are removed from OSS first and the row only after
// that succeeds, so a storage failure leaves the record in place to be retried
// on the next run rather than orphaning a public file.
func CleanupPlatformAssets(ctx context.Context, now int64) (AssetCleanupSummary, error) {
	summary := AssetCleanupSummary{RetentionDays: max(setting.AssetRetentionDays, 0)}
	if GetAssetStorage() == nil {
		return summary, ErrAssetStorageDisabled
	}

	expiredDeleted, expiredFailed, err := deletePlatformAssetBatches(ctx, func(afterID int64) ([]*model.PlatformAsset, error) {
		return model.ListExpiredPlatformAssets(now, summary.RetentionDays, afterID, assetCleanupBatchSize)
	})
	summary.ExpiredDeleted = expiredDeleted
	summary.Failed += expiredFailed
	if err != nil {
		return summary, err
	}

	staleDeleted, staleFailed, err := deletePlatformAssetBatches(ctx, func(afterID int64) ([]*model.PlatformAsset, error) {
		return model.ListStalePlatformAssetUploads(now-assetStaleUploadSeconds, afterID, assetCleanupBatchSize)
	})
	summary.StaleUploadsDeleted = staleDeleted
	summary.Failed += staleFailed
	return summary, err
}

func deletePlatformAssetBatches(ctx context.Context, next func(afterID int64) ([]*model.PlatformAsset, error)) (int, int, error) {
	deleted, failed := 0, 0
	var afterID int64
	for deleted+failed < assetCleanupMaxPerRun {
		if err := ctx.Err(); err != nil {
			return deleted, failed, err
		}
		batch, err := next(afterID)
		if err != nil {
			return deleted, failed, err
		}
		if len(batch) == 0 {
			return deleted, failed, nil
		}
		for _, asset := range batch {
			afterID = asset.ID
			if err := DeletePlatformAssetFiles(ctx, asset.UserID, asset.LogicalID); err != nil {
				failed++
				common.SysLog(fmt.Sprintf("asset cleanup: delete files of %s (user %d) failed: %v", asset.LogicalID, asset.UserID, err))
				continue
			}
			if err := model.DeletePlatformAssetByID(asset.ID); err != nil {
				failed++
				common.SysLog(fmt.Sprintf("asset cleanup: delete record %s failed: %v", asset.LogicalID, err))
				continue
			}
			deleted++
		}
	}
	return deleted, failed, nil
}
