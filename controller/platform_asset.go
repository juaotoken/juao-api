package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	platformAssetMaxFileBytes = 100 * 1024 * 1024
	platformAssetMaxPageSize  = 100
	platformAssetMaxURLs      = 20
)

func platformAssetError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"success": false, "message": message})
}

// requireAssetBalance enforces "the account must hold a positive balance" on
// write operations only; reads and deletes stay available so a user with an
// empty wallet can still manage and clean up what they already uploaded.
func requireAssetBalance(c *gin.Context) bool {
	quota, err := model.GetUserQuota(c.GetInt("id"), false)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取账户余额失败")
		return false
	}
	if quota <= 0 {
		platformAssetError(c, http.StatusPaymentRequired, "账号余额不足，无法使用素材功能")
		return false
	}
	return true
}

func assetStorageOrAbort(c *gin.Context) bool {
	if service.GetAssetStorage() == nil {
		platformAssetError(c, http.StatusServiceUnavailable, "素材存储未配置")
		return false
	}
	return true
}

func parsePlatformAssetPage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > platformAssetMaxPageSize {
		pageSize = 20
	}
	return page, pageSize
}

func platformAssetJSON(asset *model.PlatformAsset) gin.H {
	return gin.H{
		"logical_id":       asset.LogicalID,
		"logical_group_id": asset.LogicalGroupID,
		"name":             asset.Name,
		"asset_type":       asset.AssetType,
		"status":           asset.Status,
		"source_url":       asset.SourceURL,
		"storage_backend":  "oss",
		"size_bytes":       asset.SizeBytes,
		"content_type":     asset.ContentType,
		"created_at":       asset.CreatedAt,
		"updated_at":       asset.UpdatedAt,
	}
}

func truncateAssetName(name string) string {
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > model.PlatformAssetMaxNameLength {
		return string(runes[:model.PlatformAssetMaxNameLength])
	}
	return name
}

// resolveAssetGroup maps the mutually exclusive group_id / group_name form
// fields to a logical group, creating the group for group_name.
func resolveAssetGroup(c *gin.Context, userID int, groupID, groupName string) (*model.PlatformAssetGroup, bool) {
	groupID = strings.TrimSpace(groupID)
	groupName = strings.TrimSpace(groupName)
	if groupID != "" && groupName != "" {
		platformAssetError(c, http.StatusBadRequest, "group_id 与 group_name 只能填一个")
		return nil, false
	}
	if groupID != "" {
		group, err := model.GetPlatformAssetGroup(userID, groupID)
		if err != nil {
			platformAssetError(c, http.StatusBadRequest, "素材组不存在")
			return nil, false
		}
		return group, true
	}
	if groupName == "" {
		return nil, true
	}
	if len([]rune(groupName)) > model.PlatformAssetMaxGroupNameLength {
		platformAssetError(c, http.StatusBadRequest, "素材组名称不能超过 200 个字符")
		return nil, false
	}
	group, err := model.FindOrCreatePlatformAssetGroup(userID, groupName)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "创建素材组失败: "+err.Error())
		return nil, false
	}
	return group, true
}

// UploadPlatformAsset accepts a single-file multipart upload.
func UploadPlatformAsset(c *gin.Context) {
	if !requireAssetBalance(c) || !assetStorageOrAbort(c) {
		return
	}
	userID := c.GetInt("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, platformAssetMaxFileBytes+1024*1024)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		platformAssetError(c, http.StatusBadRequest, "缺少文件或文件超过 100MB")
		return
	}
	if fileHeader.Size > platformAssetMaxFileBytes {
		platformAssetError(c, http.StatusBadRequest, "单个文件不能超过 100MB")
		return
	}
	group, ok := resolveAssetGroup(c, userID, c.PostForm("group_id"), c.PostForm("group_name"))
	if !ok {
		return
	}
	assetType, ok := service.AssetTypeFromFileName(fileHeader.Filename)
	if !ok {
		assetType = service.AssetTypeFromContentType(fileHeader.Header.Get("Content-Type"))
	}
	if assetType == "" {
		platformAssetError(c, http.StatusBadRequest, "仅支持图片、视频、音频文件")
		return
	}

	quotaBytes, _, err := model.GetUserAssetQuotaBytes(userID)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取存储配额失败")
		return
	}
	asset := &model.PlatformAsset{
		LogicalID: model.NewPlatformAssetID(model.PlatformAssetIDPrefix),
		UserID:    userID,
		AssetType: assetType,
		Name:      truncateAssetName(c.PostForm("name")),
		SizeBytes: fileHeader.Size,
	}
	if asset.Name == "" {
		asset.Name = truncateAssetName(fileHeader.Filename)
	}
	if group != nil {
		asset.LogicalGroupID = group.LogicalGroupID
	}
	reserved, err := model.ReservePlatformAsset(asset, quotaBytes)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "保存素材记录失败: "+err.Error())
		return
	}
	if !reserved {
		platformAssetError(c, http.StatusBadRequest, "存储空间不足，请清理素材或联系管理员扩容")
		return
	}

	src, err := fileHeader.Open()
	if err != nil {
		_ = model.DeletePlatformAssetByID(asset.ID)
		platformAssetError(c, http.StatusBadRequest, "读取文件失败")
		return
	}
	defer src.Close()

	storage := service.GetAssetStorage()
	key := service.AssetObjectKey(userID, asset.LogicalID, fileHeader.Filename)
	contentType := service.AssetContentType(fileHeader.Header.Get("Content-Type"), nil)
	asset.ObjectKey = key
	if err = storage.Put(c.Request.Context(), key, src, fileHeader.Size, contentType); err != nil {
		_ = model.DeletePlatformAssetByID(asset.ID)
		platformAssetError(c, http.StatusBadGateway, "上传到对象存储失败: "+err.Error())
		return
	}
	if err = model.ActivatePlatformAsset(asset.ID, key, contentType, storage.PublicURL(key)); err != nil {
		_ = service.DeleteAssetObject(c.Request.Context(), key)
		_ = model.DeletePlatformAssetByID(asset.ID)
		platformAssetError(c, http.StatusInternalServerError, "保存素材记录失败")
		return
	}
	asset.Status = model.PlatformAssetStatusActive
	asset.ObjectKey = key
	asset.ContentType = contentType
	asset.SourceURL = storage.PublicURL(key)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "素材上传成功", "data": platformAssetJSON(asset)})
}

type createPlatformAssetRequest struct {
	SourceURLs []string `json:"source_urls"`
	SourceURL  string   `json:"source_url"`
	AssetType  string   `json:"asset_type"`
	Name       string   `json:"name"`
	GroupID    string   `json:"group_id"`
	GroupName  string   `json:"group_name"`
}

// CreatePlatformAssetsFromURLs downloads each URL server-side and stores a
// copy in the platform bucket, so the asset keeps working after the original
// link expires.
func CreatePlatformAssetsFromURLs(c *gin.Context) {
	if !requireAssetBalance(c) || !assetStorageOrAbort(c) {
		return
	}
	var req createPlatformAssetRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		platformAssetError(c, http.StatusBadRequest, "参数错误")
		return
	}
	urls := req.SourceURLs
	if strings.TrimSpace(req.SourceURL) != "" {
		urls = append(urls, req.SourceURL)
	}
	if len(urls) == 0 {
		platformAssetError(c, http.StatusBadRequest, "请提供素材 URL")
		return
	}
	if len(urls) > platformAssetMaxURLs {
		platformAssetError(c, http.StatusBadRequest, "单次最多导入 20 个 URL")
		return
	}
	userID := c.GetInt("id")
	group, ok := resolveAssetGroup(c, userID, req.GroupID, req.GroupName)
	if !ok {
		return
	}

	created := make([]gin.H, 0, len(urls))
	failed := make([]gin.H, 0)
	for _, rawURL := range urls {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		quotaBytes, _, err := model.GetUserAssetQuotaBytes(userID)
		if err != nil {
			failed = append(failed, gin.H{"source_url": rawURL, "error": "读取存储配额失败"})
			continue
		}
		usedBytes, err := model.GetUserAssetUsedBytes(userID)
		if err != nil {
			failed = append(failed, gin.H{"source_url": rawURL, "error": "读取存储用量失败"})
			continue
		}
		remaining := quotaBytes - usedBytes
		if remaining <= 0 {
			failed = append(failed, gin.H{"source_url": rawURL, "error": "存储空间不足"})
			continue
		}
		data, contentType, err := service.DownloadAssetURL(c.Request.Context(), rawURL, remaining)
		if err != nil {
			failed = append(failed, gin.H{"source_url": rawURL, "error": err.Error()})
			continue
		}
		assetType := strings.TrimSpace(req.AssetType)
		if assetType == "" {
			assetType = service.AssetTypeFromContentType(contentType)
		}
		if assetType == "" {
			assetType, _ = service.AssetTypeFromFileName(service.AssetFileNameFromURL(rawURL))
		}
		if assetType == "" {
			failed = append(failed, gin.H{"source_url": rawURL, "error": "无法识别素材类型"})
			continue
		}
		fileName := service.AssetFileNameFromURL(rawURL)
		asset := &model.PlatformAsset{
			LogicalID:   model.NewPlatformAssetID(model.PlatformAssetIDPrefix),
			UserID:      userID,
			AssetType:   assetType,
			Name:        truncateAssetName(req.Name),
			SizeBytes:   int64(len(data)),
			ContentType: contentType,
		}
		if asset.Name == "" {
			asset.Name = truncateAssetName(fileName)
		}
		if group != nil {
			asset.LogicalGroupID = group.LogicalGroupID
		}
		reserved, err := model.ReservePlatformAsset(asset, quotaBytes)
		if err != nil {
			failed = append(failed, gin.H{"source_url": rawURL, "error": "保存素材记录失败"})
			continue
		}
		if !reserved {
			failed = append(failed, gin.H{"source_url": rawURL, "error": "存储空间不足"})
			continue
		}
		storedURL, err := service.StoreAssetBytes(c.Request.Context(), userID, asset.LogicalID, fileName, contentType, data)
		if err != nil {
			_ = model.DeletePlatformAssetByID(asset.ID)
			failed = append(failed, gin.H{"source_url": rawURL, "error": "转存对象存储失败: " + err.Error()})
			continue
		}
		asset.ObjectKey = service.AssetObjectKey(userID, asset.LogicalID, fileName)
		asset.SourceURL = storedURL
		if err = model.ActivatePlatformAsset(asset.ID, asset.ObjectKey, contentType, storedURL); err != nil {
			_ = service.DeleteAssetObject(c.Request.Context(), asset.ObjectKey)
			_ = model.DeletePlatformAssetByID(asset.ID)
			failed = append(failed, gin.H{"source_url": rawURL, "error": "保存素材记录失败"})
			continue
		}
		asset.Status = model.PlatformAssetStatusActive
		asset.ContentType = contentType
		created = append(created, platformAssetJSON(asset))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": len(created) > 0,
		"message": "素材导入完成",
		"data":    gin.H{"items": created, "failed": failed},
	})
}

func ListPlatformAssets(c *gin.Context) {
	page, pageSize := parsePlatformAssetPage(c)
	userID := c.GetInt("id")
	groupID := strings.TrimSpace(c.Query("group_id"))
	ungrouped := c.Query("ungrouped") == "1" || c.Query("ungrouped") == "true"
	keyword := strings.TrimSpace(c.Query("keyword"))
	assets, total, err := model.ListPlatformAssets(userID, groupID, ungrouped, keyword, (page-1)*pageSize, pageSize)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取素材失败")
		return
	}
	groupIDs := make([]string, 0, len(assets))
	for _, asset := range assets {
		if asset.LogicalGroupID != "" {
			groupIDs = append(groupIDs, asset.LogicalGroupID)
		}
	}
	names, err := model.GetPlatformAssetGroupNames(userID, groupIDs)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取素材组失败")
		return
	}
	items := make([]gin.H, 0, len(assets))
	for _, asset := range assets {
		item := platformAssetJSON(asset)
		item["group_name"] = names[asset.LogicalGroupID]
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items, "total": total, "page": page, "page_size": pageSize}})
}

func GetPlatformAsset(c *gin.Context) {
	asset, ok := ownedPlatformAssetOrAbort(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": platformAssetJSON(asset)})
}

func ownedPlatformAssetOrAbort(c *gin.Context) (*model.PlatformAsset, bool) {
	asset, err := model.GetPlatformAsset(c.GetInt("id"), c.Param("logical_id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			platformAssetError(c, http.StatusNotFound, "素材不存在")
		} else {
			platformAssetError(c, http.StatusInternalServerError, "读取素材失败")
		}
		return nil, false
	}
	return asset, true
}

type updatePlatformAssetRequest struct {
	Name           string `json:"name"`
	LogicalGroupID string `json:"logical_group_id"`
	GroupName      string `json:"group_name"`
	SetUngrouped   bool   `json:"set_ungrouped"`
}

// UpdatePlatformAsset renames an asset and/or moves it between groups.
func UpdatePlatformAsset(c *gin.Context) {
	var req updatePlatformAssetRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		platformAssetError(c, http.StatusBadRequest, "参数错误")
		return
	}
	asset, ok := ownedPlatformAssetOrAbort(c)
	if !ok {
		return
	}
	updates := map[string]any{}
	if name := truncateAssetName(req.Name); name != "" {
		updates["name"] = name
	}
	if req.SetUngrouped {
		updates["logical_group_id"] = ""
	} else if req.LogicalGroupID != "" || req.GroupName != "" {
		group, ok := resolveAssetGroup(c, asset.UserID, req.LogicalGroupID, req.GroupName)
		if !ok {
			return
		}
		updates["logical_group_id"] = group.LogicalGroupID
	}
	if len(updates) == 0 {
		platformAssetError(c, http.StatusBadRequest, "没有可更新的字段")
		return
	}
	if err := model.UpdatePlatformAsset(asset, updates); err != nil {
		platformAssetError(c, http.StatusInternalServerError, "更新素材失败")
		return
	}
	if err := model.DB.Where("id = ?", asset.ID).First(asset).Error; err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取素材失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "素材已更新", "data": platformAssetJSON(asset)})
}

func DeletePlatformAsset(c *gin.Context) {
	asset, ok := ownedPlatformAssetOrAbort(c)
	if !ok {
		return
	}
	if err := model.DeletePlatformAssetByID(asset.ID); err != nil {
		platformAssetError(c, http.StatusInternalServerError, "删除素材失败")
		return
	}
	// The row is the source of truth for quota accounting; a failed object
	// delete only leaves an orphaned blob, not an inconsistent library.
	_ = service.DeleteAssetObject(c.Request.Context(), asset.ObjectKey)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "素材已删除"})
}

func GetPlatformAssetStorageUsage(c *gin.Context) {
	userID := c.GetInt("id")
	quotaBytes, overridden, err := model.GetUserAssetQuotaBytes(userID)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取存储配额失败")
		return
	}
	usedBytes, err := model.GetUserAssetUsedBytes(userID)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取存储用量失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"used_bytes":  usedBytes,
		"quota_bytes": quotaBytes,
		"enabled":     service.GetAssetStorage() != nil,
		"overridden":  overridden,
	}})
}

type createAssetGroupRequest struct {
	Name string `json:"name"`
}

func CreatePlatformAssetGroup(c *gin.Context) {
	if !requireAssetBalance(c) {
		return
	}
	var req createAssetGroupRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		platformAssetError(c, http.StatusBadRequest, "参数错误")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		platformAssetError(c, http.StatusBadRequest, "素材组名称不能为空")
		return
	}
	if len([]rune(name)) > model.PlatformAssetMaxGroupNameLength {
		platformAssetError(c, http.StatusBadRequest, "素材组名称不能超过 200 个字符")
		return
	}
	group, err := model.FindOrCreatePlatformAssetGroup(c.GetInt("id"), name)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "创建素材组失败: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"logical_group_id": group.LogicalGroupID,
		"name":             group.Name,
		"created_at":       group.CreatedAt,
	}})
}

func ListPlatformAssetGroups(c *gin.Context) {
	page, pageSize := parsePlatformAssetPage(c)
	userID := c.GetInt("id")
	items, total, ungrouped, err := model.ListPlatformAssetGroups(userID, (page-1)*pageSize, pageSize)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取素材组失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"items":           items,
		"total":           total,
		"page":            page,
		"page_size":       pageSize,
		"ungrouped_count": ungrouped,
	}})
}

func DeletePlatformAssetGroup(c *gin.Context) {
	err := model.DeletePlatformAssetGroup(c.GetInt("id"), c.Param("logical_group_id"))
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "素材组已删除"})
	case errors.Is(err, model.ErrPlatformAssetGroupNotEmpty):
		platformAssetError(c, http.StatusBadRequest, "素材组下还有素材，请先清空或整理")
	case errors.Is(err, gorm.ErrRecordNotFound):
		platformAssetError(c, http.StatusNotFound, "素材组不存在")
	default:
		platformAssetError(c, http.StatusInternalServerError, "删除素材组失败")
	}
}

type moveAssetGroupsRequest struct {
	GroupIDs []string `json:"group_ids"`
}

// MovePlatformAssetGroupsToUngrouped backs the "整理素材组" dialog.
func MovePlatformAssetGroupsToUngrouped(c *gin.Context) {
	var req moveAssetGroupsRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		platformAssetError(c, http.StatusBadRequest, "参数错误")
		return
	}
	if len(req.GroupIDs) == 0 {
		platformAssetError(c, http.StatusBadRequest, "请选择要整理的素材组")
		return
	}
	if len(req.GroupIDs) > platformAssetMaxPageSize {
		platformAssetError(c, http.StatusBadRequest, "单次最多整理 100 个素材组")
		return
	}
	moved, err := model.MovePlatformAssetGroupsToUngrouped(c.GetInt("id"), req.GroupIDs)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "整理素材组失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "素材已移入未分组", "data": gin.H{"moved": moved}})
}

type adminAssetQuotaRequest struct {
	UserID       int   `json:"user_id"`
	QuotaMB      int64 `json:"quota_mb"`
	ResetDefault bool  `json:"reset_default"`
}

// AdminUpdateAssetQuota sets a per-user asset storage quota; reset_default
// removes the override so the user follows the platform default again.
func AdminUpdateAssetQuota(c *gin.Context) {
	var req adminAssetQuotaRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.UserID <= 0 {
		platformAssetError(c, http.StatusBadRequest, "参数错误")
		return
	}
	if !req.ResetDefault && req.QuotaMB < 0 {
		platformAssetError(c, http.StatusBadRequest, "配额不能为负数")
		return
	}
	quotaBytes := int64(-1)
	if !req.ResetDefault {
		quotaBytes = req.QuotaMB * 1024 * 1024
	}
	if err := model.SetUserAssetQuotaBytes(req.UserID, quotaBytes); err != nil {
		platformAssetError(c, http.StatusInternalServerError, "保存配额失败")
		return
	}
	effective, overridden, err := model.GetUserAssetQuotaBytes(req.UserID)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取配额失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"user_id":     req.UserID,
		"quota_bytes": effective,
		"overridden":  overridden,
	}})
}

func AdminGetAssetQuota(c *gin.Context) {
	userID, err := strconv.Atoi(c.Query("user_id"))
	if err != nil || userID <= 0 {
		platformAssetError(c, http.StatusBadRequest, "参数错误")
		return
	}
	quotaBytes, overridden, err := model.GetUserAssetQuotaBytes(userID)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取配额失败")
		return
	}
	usedBytes, err := model.GetUserAssetUsedBytes(userID)
	if err != nil {
		platformAssetError(c, http.StatusInternalServerError, "读取存储用量失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"user_id":             userID,
		"quota_bytes":         quotaBytes,
		"used_bytes":          usedBytes,
		"overridden":          overridden,
		"default_quota_bytes": model.PlatformAssetDefaultQuotaBytes(),
	}})
}
