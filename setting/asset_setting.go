package setting

// AssetDefaultQuotaMB is the platform asset library storage granted to every
// user who has no per-user override (see model.UserAssetSetting).
var AssetDefaultQuotaMB = 100

// AssetRetentionDays is how long an uploaded asset is kept, counted from its
// upload time, for users without a per-user override. 0 keeps assets forever.
var AssetRetentionDays = 0

// AssetMaxRetentionDays bounds the configurable retention (10 years).
const AssetMaxRetentionDays = 3650

// AssetDownloadProxyEnabled routes task video downloads for the asset library
// through juao-proxy. Direct connections to the upstream TOS bucket in
// Singapore measured 12-21 KB/s from the Hangzhou machines, while the proxy
// delivered several MB/s, so the proxy is on by default.
var AssetDownloadProxyEnabled = true

// AssetProxyDownloadConcurrency is the number of parallel range requests made
// through juao-proxy. One connection already saturates the proxy.
var AssetProxyDownloadConcurrency = 1

// AssetDirectDownloadConcurrency is the number of parallel range requests made
// without the proxy; parallel ranges are what make a direct download usable.
var AssetDirectDownloadConcurrency = 8

// AssetMaxDownloadConcurrency bounds both concurrency settings.
const AssetMaxDownloadConcurrency = 16

// AssetDownloadProxyAddress is the juao-proxy SOCKS5 endpoint (host:port).
// Overridden by the ASSET_DOWNLOAD_PROXY environment variable at startup.
var AssetDownloadProxyAddress = "juao-proxy:7890"
