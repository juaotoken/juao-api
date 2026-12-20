package model

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// IsSecurityLimitOption reports keys owned by the Security & Limits page.
// They never enter OptionMap and are only written through the dedicated API.
func IsSecurityLimitOption(key string) bool {
	return strings.HasPrefix(key, security_limits.OptionPrefix)
}

// SecurityLimitRows returns every stored override and meta row.
func SecurityLimitRows() (map[string]string, error) {
	var options []Option
	err := DB.Where(clause.Like{Column: clause.Column{Name: "key"}, Value: security_limits.OptionPrefix + "%"}).Find(&options).Error
	if err != nil {
		return nil, err
	}
	rows := make(map[string]string, len(options))
	for _, option := range options {
		if IsSecurityLimitOption(option.Key) {
			rows[option.Key] = option.Value
		}
	}
	return rows, nil
}

// ReloadSecurityLimits rebuilds the runtime limits from the database.
func ReloadSecurityLimits() error {
	rows, err := SecurityLimitRows()
	if err != nil {
		return err
	}
	applySecurityLimitRows(rows)
	return nil
}

func applySecurityLimitRows(rows map[string]string) {
	for _, err := range security_limits.Apply(rows) {
		common.SysError("invalid security limit option ignored: " + err.Error())
	}
}

// SaveSecurityLimitOverrides upserts set and deletes del in one transaction,
// then reloads the runtime limits on this node.
func SaveSecurityLimitOverrides(set map[string]string, del []string) error {
	err := DB.Transaction(func(tx *gorm.DB) error {
		if len(del) > 0 {
			if err := tx.Where(clause.IN{Column: clause.Column{Name: "key"}, Values: toAnySlice(del)}).Delete(&Option{}).Error; err != nil {
				return err
			}
		}
		for key, value := range set {
			if err := tx.Save(&Option{Key: key, Value: value}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return ReloadSecurityLimits()
}

func toAnySlice(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// ListLimitedUserSessions lists the sessions that count towards the active
// session cap (active and unexpired, whatever their auth version), most
// recently used first.
func ListLimitedUserSessions(userID int, now int64, limit int) ([]UserSession, error) {
	if userID <= 0 {
		return nil, ErrUserSessionInvalid
	}
	var sessions []UserSession
	err := DB.Where("user_id = ? AND status = ? AND expires_at > ?", userID, UserSessionStatusActive, now).
		Order("last_active_at DESC").Order("created_at DESC").Limit(limit).Find(&sessions).Error
	return sessions, err
}

// RevokeUserSessionsExceptLatest keeps the keep most recently used sessions
// that count towards the cap and revokes the rest.
func RevokeUserSessionsExceptLatest(userID int, keep int, reason string) (int, error) {
	if userID <= 0 || keep < 0 {
		return 0, ErrUserSessionInvalid
	}
	var sids []string
	err := DB.Model(&UserSession{}).
		Where("user_id = ? AND status = ? AND expires_at > ?", userID, UserSessionStatusActive, time.Now().Unix()).
		Order("last_active_at DESC").Order("created_at DESC").Offset(keep).Limit(100000).Pluck("sid", &sids).Error
	if err != nil {
		return 0, err
	}
	return RevokeUserSessionsBySID(userID, sids, reason)
}

// RevokeUserSessionsBySID revokes the given sessions of one user.
func RevokeUserSessionsBySID(userID int, sids []string, reason string) (int, error) {
	revoked := 0
	for _, sid := range sids {
		ok, err := RevokeUserSession(userID, sid, reason)
		if err != nil {
			return revoked, err
		}
		if ok {
			revoked++
		}
	}
	return revoked, nil
}

// RecentLoginUsernamesByIP maps each IP to the usernames that signed in from
// it since the given time, to tell customers apart from attackers.
func RecentLoginUsernamesByIP(ips []string, since int64) (map[string][]string, error) {
	result := map[string][]string{}
	if len(ips) == 0 {
		return result, nil
	}
	var rows []struct {
		IP       string
		Username string
	}
	err := DB.Table("user_sessions").
		Select("DISTINCT user_sessions.ip AS ip, users.username AS username").
		Joins("JOIN users ON users.id = user_sessions.user_id").
		Where("user_sessions.ip IN ? AND user_sessions.created_at > ?", ips, since).
		Limit(1000).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.IP] = append(result[row.IP], row.Username)
	}
	return result, nil
}
