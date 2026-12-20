package model

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// setupSecurityLimitTestDB runs on SQLite by default; TEST_SECURITY_LIMITS_DIALECT
// selects mysql (TEST_MYSQL_DSN) or postgres (TEST_POSTGRES_DSN).
func setupSecurityLimitTestDB(t *testing.T) {
	t.Helper()
	previousDB, previousType, previousLogType := DB, common.MainDatabaseType(), common.LogDatabaseType()
	var driver gorm.Dialector
	dbType := common.DatabaseTypeSQLite
	switch dialect := os.Getenv("TEST_SECURITY_LIMITS_DIALECT"); dialect {
	case "", "sqlite":
		driver = sqlite.Open(t.TempDir() + "/limits.db")
	case "mysql":
		driver, dbType = mysql.Open(os.Getenv("TEST_MYSQL_DSN")), common.DatabaseTypeMySQL
	case "postgres":
		driver, dbType = postgres.Open(os.Getenv("TEST_POSTGRES_DSN")), common.DatabaseTypePostgreSQL
	default:
		t.Fatalf("unsupported TEST_SECURITY_LIMITS_DIALECT %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Migrator().DropTable(&Option{}))
	require.NoError(t, db.AutoMigrate(&Option{}))
	DB = db
	common.SetDatabaseTypes(dbType, dbType)
	t.Cleanup(func() {
		security_limits.Apply(nil)
		_ = db.Migrator().DropTable(&Option{})
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		DB = previousDB
		common.SetDatabaseTypes(previousType, previousLogType)
	})
}

func TestSecurityLimitOverridesPersistAndRestore(t *testing.T) {
	setupSecurityLimitTestDB(t)
	require.NoError(t, DB.Create(&Option{Key: "GlobalApiRateLimitUnrelated", Value: "x"}).Error)

	require.NoError(t, SaveSecurityLimitOverrides(map[string]string{
		"security_limits.ct.count":    "5",
		"security_limits.ct.duration": "60",
		"security_limits.meta.ct":     `{"by":"root","at":1}`,
	}, nil))
	assert.Equal(t, 5, security_limits.Current().Rate("CT").Count)

	// An update overwrites in place.
	require.NoError(t, SaveSecurityLimitOverrides(map[string]string{"security_limits.ct.count": "7"}, nil))
	assert.Equal(t, 7, security_limits.Current().Rate("CT").Count)

	// A restart reloads overrides from the table.
	security_limits.Apply(nil)
	require.NoError(t, ReloadSecurityLimits())
	assert.Equal(t, security_limits.RateRule{Enabled: common.CriticalRateLimitEnable, Count: 7, Duration: 60}, security_limits.Current().Rate("CT"))

	rows, err := SecurityLimitRows()
	require.NoError(t, err)
	assert.Len(t, rows, 3, "only prefixed rows are returned")

	// Restore default deletes the rows.
	require.NoError(t, SaveSecurityLimitOverrides(nil, []string{"security_limits.ct.count", "security_limits.ct.duration", "security_limits.meta.ct"}))
	assert.Equal(t, security_limits.Baseline().Rate("CT"), security_limits.Current().Rate("CT"))
	rows, err = SecurityLimitRows()
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestSecurityLimitKeysRejectedByGenericOptionAPI(t *testing.T) {
	require.Error(t, validateOptionValue("security_limits.ct.count", "5"))
}

func TestLoginFailureReasonsStayInternal(t *testing.T) {
	setupSecurityLimitTestDB(t)
	require.NoError(t, DB.AutoMigrate(&User{}))
	t.Cleanup(func() { _ = DB.Migrator().DropTable(&User{}) })
	hash, err := common.Password2Hash("right-password")
	require.NoError(t, err)
	require.NoError(t, DB.Create(&User{Username: "active", Password: hash, Status: common.UserStatusEnabled, AffCode: "a1"}).Error)
	require.NoError(t, DB.Create(&User{Username: "banned", Password: hash, Status: common.UserStatusDisabled, AffCode: "a2"}).Error)

	cases := []struct{ username, password, reason string }{
		{"nobody", "right-password", LoginFailureUserNotFound},
		{"active", "wrong", LoginFailureWrongPassword},
		{"banned", "wrong", LoginFailureWrongPassword},
		{"banned", "right-password", LoginFailureUserDisabled},
	}
	for _, tc := range cases {
		user := User{Username: tc.username, Password: tc.password}
		err := user.ValidateAndFill()
		require.ErrorIs(t, err, ErrInvalidCredentials, tc.username)
		assert.Equal(t, ErrInvalidCredentials.Error(), err.Error(), "the message must not reveal the reason")
		assert.Equal(t, tc.reason, LoginFailureReason(err))
	}
	user := User{Username: "active", Password: "right-password"}
	require.NoError(t, user.ValidateAndFill())
}

func TestSecurityLimitSessionQueries(t *testing.T) {
	setupSecurityLimitTestDB(t)
	require.NoError(t, DB.Migrator().DropTable(&User{}, &UserSession{}))
	require.NoError(t, DB.AutoMigrate(&User{}, &UserSession{}))
	t.Cleanup(func() { _ = DB.Migrator().DropTable(&User{}, &UserSession{}) })
	user := &User{Username: "holder", Password: "x", Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "s1"}
	require.NoError(t, DB.Create(user).Error)
	now := time.Now().Unix()
	for i, ip := range []string{"10.0.0.1", "10.0.0.1", "10.0.0.2", "10.0.0.3"} {
		require.NoError(t, DB.Create(&UserSession{
			SID: fmt.Sprintf("s-%d", i), UserID: user.Id, UserAuthVersion: int64(i%2 + 1), Status: UserSessionStatusActive,
			RefreshHash: "h", LoginMethod: "password", IP: ip, LastActiveAt: now - int64(i), ExpiresAt: now + 600,
		}).Error)
	}

	users, err := RecentLoginUsernamesByIP([]string{"10.0.0.1", "10.0.0.9"}, now-3600)
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"10.0.0.1": {"holder"}}, users)

	revoked, err := RevokeUserSessionsExceptLatest(user.Id, 1, "test")
	require.NoError(t, err)
	assert.Equal(t, 3, revoked, "sessions of an older auth version also count and are revoked")
	left, err := ListLimitedUserSessions(user.Id, now, 10)
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, "s-0", left[0].SID)
}
