package setting

// AssetDefaultQuotaMB is the platform asset library storage granted to every
// user who has no per-user override (see model.UserAssetSetting).
var AssetDefaultQuotaMB = 100

// AssetRetentionDays is how long an uploaded asset is kept, counted from its
// upload time, for users without a per-user override. 0 keeps assets forever.
var AssetRetentionDays = 0

// AssetMaxRetentionDays bounds the configurable retention (10 years).
const AssetMaxRetentionDays = 3650
