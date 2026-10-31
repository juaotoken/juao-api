package model

import "math"

// TaskCostSummary is the three-number cost breakdown a task log shows:
// the undiscounted price, the group ratio applied to it, and the quota actually
// charged. Task logs are the only consumer; it rides along in private_data so
// no schema change is needed.
//
// Invariant: ConsumedQuota == round(OriginalQuota × Discount). OriginalQuota is
// a float because it is derived from the charged integer quota divided by the
// discount, and rounding it to an integer first would break that identity.
type TaskCostSummary struct {
	OriginalQuota float64 `json:"original_quota"`
	Discount      float64 `json:"discount"`
	ConsumedQuota int     `json:"consumed_quota"`
}

// NewTaskCostSummary builds a cost summary for a task.
//
// consumedQuota is what the user is actually charged. originalQuota is the
// undiscounted price when the caller knows it (the submit-time estimate and the
// expression settlement both do); pass nil to derive it from consumedQuota and
// discount. An unusable discount (zero, negative, NaN, +Inf) is normalized to 1
// so the log never shows a negative or non-finite price, and the derived
// original then equals the charge.
func NewTaskCostSummary(consumedQuota int, discount float64, originalQuota *float64) *TaskCostSummary {
	if consumedQuota < 0 {
		consumedQuota = 0
	}
	if math.IsNaN(discount) || math.IsInf(discount, 0) || discount <= 0 {
		discount = 1
	}
	original := float64(consumedQuota) / discount
	if originalQuota != nil {
		value := *originalQuota
		if !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 {
			original = value
		}
	}
	return &TaskCostSummary{
		OriginalQuota: original,
		Discount:      discount,
		ConsumedQuota: consumedQuota,
	}
}

// WithConsumed returns a copy of the summary reported as charging consumedQuota
// while keeping the original price. A full refund uses it to zero the charge
// without losing how much the task was estimated to cost.
func (s *TaskCostSummary) WithConsumed(consumedQuota int) *TaskCostSummary {
	if s == nil {
		return nil
	}
	if consumedQuota < 0 {
		consumedQuota = 0
	}
	return &TaskCostSummary{
		OriginalQuota: s.OriginalQuota,
		Discount:      s.Discount,
		ConsumedQuota: consumedQuota,
	}
}
