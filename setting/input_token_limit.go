package setting

// InputTokenLimitEnabled 开启后，请求选定渠道后若估算输入 token 数超过
// InputTokenLimit，直接以 400 拒绝，不转发上游。
var InputTokenLimitEnabled = true

// InputTokenLimit 是单次请求允许的估算输入 token 数上限。
var InputTokenLimit = 1000000
