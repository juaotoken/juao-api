package security_limits

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildOverridesBaselineAndRestoresOnRemoval(t *testing.T) {
	t.Cleanup(func() { Apply(nil) })

	base := Baseline()
	assert.Equal(t, RateRule{Enabled: common.CriticalRateLimitEnable, Count: common.CriticalRateLimitNum, Duration: common.CriticalRateLimitDuration}, base.Rate(Critical))
	assert.True(t, base.HealthCheckExempt, "health check exemption defaults to on")

	errs := Apply(map[string]string{
		"security_limits.ct.count":            "5",
		"security_limits.ct.duration":         " 60 ",
		"security_limits.ga.enabled":          "false",
		"security_limits.session.active":      "3",
		"security_limits.health_check.exempt": "false",
		"security_limits.meta.ct":             `{"by":"root","at":1}`,
		"security_limits.ct.count.extra":      "1",
		"security_limits.gw.count":            "0",
	})
	assert.Len(t, errs, 2, "unknown key and out-of-range value are rejected")

	s := Current()
	assert.Equal(t, RateRule{Enabled: common.CriticalRateLimitEnable, Count: 5, Duration: 60}, s.Rate(Critical))
	assert.False(t, s.Rate(GlobalAPI).Enabled)
	assert.Equal(t, common.GlobalWebRateLimitNum, s.Rate(GlobalWeb).Count, "invalid override keeps baseline")
	assert.Equal(t, 3, s.SessionActive)
	assert.False(t, s.HealthCheckExempt)
	assert.Len(t, s.Overrides, 5)

	Apply(map[string]string{})
	assert.Equal(t, base.Rate(Critical), Current().Rate(Critical))
	assert.Equal(t, base.SessionActive, Current().SessionActive)
}

func TestValidate(t *testing.T) {
	cases := []struct {
		key, value string
		ok         bool
	}{
		{"security_limits.ct.count", "100000", true},
		{"security_limits.ct.count", "100001", false},
		{"security_limits.ga.duration", "86400", true},
		{"security_limits.ga.duration", "0", false},
		{"security_limits.sr.enabled", "true", true},
		{"security_limits.sr.enabled", "yes", false},
		{"security_limits.ex.enabled", "false", false},
		{"security_limits.uq.enabled", "false", false},
		{"security_limits.CT.count", "5", false},
		{"security_limits.dw.count", "5", false},
		{"security_limits.session.issuance_window", "86400", true},
		{"security_limits.session.issuance_window", "999999999", false},
		{"security_limits.health_check.exempt", "true", true},
		{"other.ct.count", "5", false},
	}
	for _, tc := range cases {
		err := Validate(tc.key, tc.value)
		if tc.ok {
			require.NoError(t, err, tc.key)
		} else {
			require.Error(t, err, tc.key+"="+tc.value)
		}
	}
}
