package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
)

const (
	// archivedTaskVideoModelPrefix selects the models whose finished videos are
	// copied into the owner's asset library. Their upstream (BytePlus via a
	// resale gateway) hands out TOS links that expire after 24 hours.
	archivedTaskVideoModelPrefix = "dreamina-seedance-"
	// archivedTaskVideoGroupName is the asset group the copies are filed under.
	archivedTaskVideoGroupName = "视频生成"
	// taskVideoArchiveTimeout bounds one download + upload so a stuck upstream
	// cannot hold the polling pass, which runs under a renewed lease.
	taskVideoArchiveTimeout = 5 * time.Minute
)

// downloadTaskVideo fetches a finished task video through juao-proxy or with
// parallel direct ranges, under the asset library's SSRF guard; tests replace
// it because that guard refuses the loopback address of a local test server.
var downloadTaskVideo = DownloadTaskVideoURL

func shouldArchiveTaskVideo(task *model.Task) bool {
	return task != nil && task.Status == model.TaskStatusSuccess &&
		strings.HasPrefix(task.Properties.OriginModelName, archivedTaskVideoModelPrefix)
}

// archiveTaskVideo copies a finished task's video into the task owner's asset
// library and returns its permanent URL. The copy is an ordinary asset: it is
// visible only to that user, counts against that user's storage quota, and
// expires under the user's asset retention. It reserves the quota before
// uploading and releases the reservation on any failure, exactly like a URL
// import, so a failure never leaves storage charged.
func archiveTaskVideo(ctx context.Context, task *model.Task, sourceURL string) (*model.PlatformAsset, error) {
	if GetAssetStorage() == nil {
		return nil, ErrAssetStorageDisabled
	}
	userID := task.UserId
	quotaBytes, _, err := model.GetUserAssetQuotaBytes(userID)
	if err != nil {
		return nil, fmt.Errorf("read asset quota: %w", err)
	}
	usedBytes, err := model.GetUserAssetUsedBytes(userID)
	if err != nil {
		return nil, fmt.Errorf("read asset usage: %w", err)
	}
	if quotaBytes-usedBytes <= 0 {
		return nil, errors.New("asset storage is full")
	}

	ctx, cancel := context.WithTimeout(ctx, taskVideoArchiveTimeout)
	defer cancel()
	data, contentType, err := downloadTaskVideo(ctx, sourceURL, quotaBytes-usedBytes)
	if err != nil {
		return nil, fmt.Errorf("download video: %w", err)
	}

	group, err := model.FindOrCreatePlatformAssetGroup(userID, archivedTaskVideoGroupName)
	if err != nil {
		return nil, fmt.Errorf("resolve asset group: %w", err)
	}
	fileName := task.TaskID + ".mp4"
	asset := &model.PlatformAsset{
		LogicalID:      model.NewPlatformAssetID(model.PlatformAssetIDPrefix),
		UserID:         userID,
		LogicalGroupID: group.LogicalGroupID,
		Name:           fileName,
		AssetType:      "Video",
		SizeBytes:      int64(len(data)),
		ContentType:    contentType,
	}
	reserved, err := model.ReservePlatformAsset(asset, quotaBytes)
	if err != nil {
		return nil, fmt.Errorf("reserve asset: %w", err)
	}
	if !reserved {
		return nil, errors.New("asset storage is full")
	}
	storedURL, err := StoreAssetBytes(ctx, userID, asset.LogicalID, fileName, contentType, data)
	if err != nil {
		_ = model.DeletePlatformAssetByID(asset.ID)
		return nil, fmt.Errorf("upload video: %w", err)
	}
	asset.ObjectKey = AssetObjectKey(userID, asset.LogicalID, fileName)
	if err = model.ActivatePlatformAsset(asset.ID, asset.ObjectKey, contentType, storedURL); err != nil {
		_ = DeletePlatformAssetFiles(ctx, userID, asset.LogicalID)
		_ = model.DeletePlatformAssetByID(asset.ID)
		return nil, fmt.Errorf("activate asset: %w", err)
	}
	asset.Status = model.PlatformAssetStatusActive
	asset.SourceURL = storedURL
	return asset, nil
}

// discardTaskVideoArchive removes an archived copy whose task was finished
// by another poll. The OSS files go first, mirroring asset deletion, so a
// storage error leaves the row for the hourly asset cleanup to retry instead
// of orphaning a public file.
func discardTaskVideoArchive(ctx context.Context, asset *model.PlatformAsset) {
	if err := DeletePlatformAssetFiles(ctx, asset.UserID, asset.LogicalID); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("discard archived video %s: delete files failed: %v", asset.LogicalID, err))
		return
	}
	if err := model.DeletePlatformAssetByID(asset.ID); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("discard archived video %s: delete record failed: %v", asset.LogicalID, err))
	}
}

// applyTaskVideoArchive replaces an archivable task's upstream video link with
// its asset-library copy, in both the private result URL and the snapshot the
// user reads, and returns the created asset (nil when nothing was archived).
// A failure is logged and the task keeps the upstream link: the video was
// generated and paid for, so the task must still succeed.
func applyTaskVideoArchive(ctx context.Context, task *model.Task) *model.PlatformAsset {
	sourceURL := task.PrivateData.ResultURL
	if !shouldArchiveTaskVideo(task) || !strings.HasPrefix(sourceURL, "http") {
		return nil
	}
	asset, err := archiveTaskVideo(ctx, task, sourceURL)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("task %s: keep upstream video link, archive to asset library failed: %v", task.TaskID, err))
		return nil
	}
	archivedURL := asset.SourceURL
	task.PrivateData.ResultURL = archivedURL
	var snapshot map[string]any
	if len(task.Data) > 0 && common.Unmarshal(task.Data, &snapshot) == nil {
		if _, present := snapshot["result_url"]; present {
			snapshot["result_url"] = archivedURL
			if data, err := common.Marshal(snapshot); err == nil {
				task.Data = data
			}
		}
	}
	return asset
}
