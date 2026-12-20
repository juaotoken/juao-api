package volcvideo

import (
	"net/http"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validateResolution submits body for clientModel, already mapped by the
// channel to upstreamModel (empty when the channel has no mapping).
func validateResolution(t *testing.T, clientModel, upstreamModel string, extra map[string]any) (*relaycommon.RelayInfo, error) {
	t.Helper()
	body := map[string]any{"model": clientModel, "content": []any{map[string]any{"type": "text", "text": "湖面"}}}
	for key, value := range extra {
		body[key] = value
	}
	info := &relaycommon.RelayInfo{
		OriginModelName: clientModel,
		ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: upstreamModel},
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{},
	}
	taskErr := (&Adaptor{}).ValidateRequestAndSetAction(newTestContext(t, body), info)
	if taskErr != nil {
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
		assert.True(t, taskErr.LocalError, "rejected before anything is sent upstream")
		return info, taskErr.Error
	}
	return info, nil
}

func TestValidateRejectsAResolutionTheModelDoesNotOffer(t *testing.T) {
	for _, tc := range []struct {
		name, client, upstream, resolution, want string
	}{
		{"2.6 has no 480p", "doubao-seedance-2-6-261215", "", "480p", "doubao-seedance-2-6-261215 resolution must be one of 720p, 1080p, 4k"},
		{"2.6 flash stops at 1080p", "doubao-seedance-2-6-flash", "doubao-seedance-2-6-flash-261215", "4k", "doubao-seedance-2-6-flash resolution must be one of 720p, 1080p"},
		{"case and spacing are normalized", "doubao-seedance-2-6", "", " 480P ", "doubao-seedance-2-6 resolution must be one of 720p, 1080p, 4k"},
		{"a WxH size maps to its tier", "doubao-seedance-2-6", "", "854x480", "doubao-seedance-2-6 resolution must be one of 720p, 1080p, 4k"},
		{"2.5 has no 4k", "doubao-seedance-2-5-260628", "doubao-seedance-2-5", "4k", "doubao-seedance-2-5-260628 resolution must be one of 480p, 720p, 1080p"},
		{"2.0 fast stops at 720p", "doubao-seedance-2-0-fast", "", "1080p", "doubao-seedance-2-0-fast resolution must be one of 480p, 720p"},
		// Full Ark ids, served unmapped by Ark resellers such as 数据宝.
		{"full 2.5 id has no 4k", "doubao-seedance-2-5-260628", "", "4k", "doubao-seedance-2-5-260628 resolution must be one of 480p, 720p, 1080p"},
		{"full 2.0 fast id stops at 720p", "doubao-seedance-2-0-fast-260128", "", "1080p", "doubao-seedance-2-0-fast-260128 resolution must be one of 480p, 720p"},
		{"full 2.0 mini id stops at 720p", "doubao-seedance-2-0-mini-260615", "", "1080p", "doubao-seedance-2-0-mini-260615 resolution must be one of 480p, 720p"},
		// 2.5 flash tiers confirmed against Ark on 2026-12-20: 480p and 720p
		// succeed, 1080p and 4k are rejected.
		{"2.5 flash full id stops at 720p", "doubao-seedance-2-5-flash-261115", "", "1080p", "doubao-seedance-2-5-flash-261115 resolution must be one of 480p, 720p"},
		{"2.5 flash full id has no 4k", "doubao-seedance-2-5-flash-261115", "", "4k", "doubao-seedance-2-5-flash-261115 resolution must be one of 480p, 720p"},
		{"2.5 flash short name stops at 720p", "doubao-seedance-2-5-flash", "", "1080p", "doubao-seedance-2-5-flash resolution must be one of 480p, 720p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateResolution(t, tc.client, tc.upstream, map[string]any{"resolution": tc.resolution})
			require.Error(t, err)
			assert.Equal(t, tc.want, err.Error())
		})
	}
}

func TestValidateNamesTheClientModelNotTheMappedUpstream(t *testing.T) {
	_, err := validateResolution(t, "my-seedance", "doubao-seedance-2-6-261215", map[string]any{"resolution": "480p"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "my-seedance resolution must be one of 720p, 1080p, 4k")
	assert.NotContains(t, err.Error(), "261215", "the channel mapping is not disclosed")
}

func TestValidateAcceptsOfferedOrUnknownResolutions(t *testing.T) {
	for _, tc := range []struct {
		name, client string
		extra        map[string]any
	}{
		{"offered tier", "doubao-seedance-2-6-261215", map[string]any{"resolution": "720p"}},
		{"offered tier in capitals", "doubao-seedance-2-6-261215", map[string]any{"resolution": "4K"}},
		{"offered WxH size", "doubao-seedance-2-6-261215", map[string]any{"resolution": "1920x1080"}},
		{"no resolution: the model decides", "doubao-seedance-2-6-261215", nil},
		{"unrecognized value is left to the upstream", "doubao-seedance-2-6-261215", map[string]any{"resolution": "8k"}},
		{"undeclared model accepts every tier", "doubao-seedance-9-9", map[string]any{"resolution": "480p"}},
		{"2.0 offers 4k", "doubao-seedance-2-0", map[string]any{"resolution": "4k"}},
		{"full 2.0 id offers 4k", "doubao-seedance-2-0-260128", map[string]any{"resolution": "4k"}},
		{"full 2.5 id offers 1080p", "doubao-seedance-2-5-260628", map[string]any{"resolution": "1080p"}},
		{"2.5 flash full id offers 720p", "doubao-seedance-2-5-flash-261115", map[string]any{"resolution": "720p"}},
		{"2.5 flash full id offers 480p", "doubao-seedance-2-5-flash-261115", map[string]any{"resolution": "480p"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateResolution(t, tc.client, "", tc.extra)
			assert.NoError(t, err)
		})
	}
}

func TestValidateRejectsANonStringResolution(t *testing.T) {
	_, err := validateResolution(t, "doubao-seedance-2-6-261215", "", map[string]any{"resolution": 720})
	require.Error(t, err)
	assert.Equal(t, "resolution must be a string", err.Error())
}
