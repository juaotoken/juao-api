package authz

const (
	ResourceSecurityLimits = "security_limits"
	ActionUnblock          = "unblock"
	ActionConfigure        = "configure"
)

var (
	SecurityLimitsRead      = Permission{Resource: ResourceSecurityLimits, Action: ActionRead}
	SecurityLimitsUnblock   = Permission{Resource: ResourceSecurityLimits, Action: ActionUnblock}
	SecurityLimitsConfigure = Permission{Resource: ResourceSecurityLimits, Action: ActionConfigure}
)

func init() {
	RegisterResource(ResourceDefinition{
		Resource: ResourceSecurityLimits,
		LabelKey: "Security & Limits",
		Actions: []ActionDefinition{
			{
				Action:         ActionRead,
				LabelKey:       "View access limits",
				DescriptionKey: "View built-in limits, limited IPs and users, user sessions, and limit change history.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionUnblock,
				LabelKey:       "Unblock IPs and users",
				DescriptionKey: "Clear the counters of a specific IP or user and revoke a user's sessions.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionConfigure,
				LabelKey:       "Change access limits",
				DescriptionKey: "Change limit values and switches site-wide, or restore their defaults.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
		},
	})
}
