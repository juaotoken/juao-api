package volcvideo

// ChannelTypeName is the display name for channel type 500 (Volcengine Video).
const ChannelTypeName = "Volcengine Video"

// ModelList enumerates the task models served through this adaptor. It has to
// list every name a channel exposes, because a name no entry covers gets no
// usage schema and its tiered pricing expression cannot be saved. The upstream
// serves Seedance without the Ark endpoint suffix the doubao plugin uses
// (doubao-seedance-2-5, not doubao-seedance-2-5-260628).
//
// The dreamina-seedance-* entries are the overseas family served by
// apihub.dengjia-ai.com, which speaks the same wire protocol. Those names keep
// the date suffix and add a -max tier, and the upstream only answers to the
// full spelling.
var ModelList = []string{
	"doubao-seedance-2-0",
	"doubao-seedance-2-0-fast",
	"doubao-seedance-2-0-mini",
	"doubao-seedance-2-5",
	"doubao-seedance-2-0-260128",
	"doubao-seedance-2-0-fast-260128",
	"doubao-seedance-2-0-mini-260615",
	"doubao-seedance-2-5-260628",
	"doubao-seedance-2-5-flash-261115",
	"doubao-seedance-2-6-261215",
	"doubao-seedance-2-6-flash-261215",
	"dreamina-seedance-2-0-260128-max",
	"dreamina-seedance-2-0-fast-260128-max",
	"dreamina-seedance-2-0-mini-260615-max",
	"dreamina-seedance-2-5-260628-max",
	"dreamina-seedance-2-5-flash-261115-max",
}
