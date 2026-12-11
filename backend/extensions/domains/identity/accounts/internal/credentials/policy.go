package credentials

import (
	"context"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const LoginSecurityNamespace = "security.login"

// LoginSecurityPolicy holds console-editable authentication and password policies.
type LoginSecurityPolicy struct {
	PasswordMinLength                int
	PasswordRequireUppercase         bool
	PasswordRequireLowercase         bool
	PasswordRequireDigit             bool
	PasswordRequireSymbol            bool
	MaxFailedLoginAttempts           int
	LockoutDurationMinutes           int
	SessionTTLHours                  int
	ElevatedBearerTTLMinutes         int
	RequireMFAForAdmins              bool
	RequireMFAForAllUsers            bool
	AllowMagicLinkLogin              bool
	AllowSelfPasswordReset           bool
	Require2FAOnElevatedToken        bool
	AdminBatchImportMaxRows          int
	AdminBatchOpMaxUsers             int
	AdminPasswordResetRevokeSessions bool
}

type loginSecurityJSON struct {
	PasswordMinLength                int  `json:"passwordMinLength"`
	PasswordRequireUppercase         bool `json:"passwordRequireUppercase"`
	PasswordRequireLowercase         bool `json:"passwordRequireLowercase"`
	PasswordRequireDigit             bool `json:"passwordRequireDigit"`
	PasswordRequireSymbol            bool `json:"passwordRequireSymbol"`
	MaxFailedLoginAttempts           int  `json:"maxFailedLoginAttempts"`
	LockoutDurationMinutes           int  `json:"lockoutDurationMinutes"`
	SessionTTLHours                  int  `json:"sessionTtlHours"`
	ElevatedBearerTTLMinutes         int  `json:"elevatedBearerTtlMinutes"`
	RequireMFAForAdmins              bool `json:"requireMfaForAdmins"`
	RequireMFAForAllUsers            bool `json:"requireMfaForAllUsers"`
	AllowMagicLinkLogin              bool `json:"allowMagicLinkLogin"`
	AllowSelfPasswordReset           bool `json:"allowSelfPasswordReset"`
	Require2FAOnElevatedToken        bool `json:"require2faOnElevatedBearer"`
	AdminBatchImportMaxRows          int  `json:"adminBatchImportMaxRows"`
	AdminBatchOpMaxUsers             int  `json:"adminBatchOpMaxUsers"`
	AdminPasswordResetRevokeSessions bool `json:"adminPasswordResetRevokeSessions"`
}

// DefaultLoginSecurityPolicy returns balanced defaults for namespace "security.login".
func DefaultLoginSecurityPolicy() LoginSecurityPolicy {
	return LoginSecurityPolicy{
		PasswordMinLength:                8,
		PasswordRequireUppercase:         false,
		PasswordRequireLowercase:         false,
		PasswordRequireDigit:             false,
		PasswordRequireSymbol:            false,
		MaxFailedLoginAttempts:           10,
		LockoutDurationMinutes:           15,
		SessionTTLHours:                  720,
		ElevatedBearerTTLMinutes:         15,
		RequireMFAForAdmins:              false,
		RequireMFAForAllUsers:            false,
		AllowMagicLinkLogin:              true,
		AllowSelfPasswordReset:           true,
		Require2FAOnElevatedToken:        false,
		AdminBatchImportMaxRows:          500,
		AdminBatchOpMaxUsers:             100,
		AdminPasswordResetRevokeSessions: true,
	}
}

// LoadLoginSecurityPolicy overlays persisted "security.login" settings onto defaults.
func LoadLoginSecurityPolicy(ctx context.Context, reader runtimecfg.Reader) LoginSecurityPolicy {
	def := DefaultLoginSecurityPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, LoginSecurityNamespace, loginSecurityJSON{
		PasswordMinLength:                def.PasswordMinLength,
		PasswordRequireUppercase:         def.PasswordRequireUppercase,
		PasswordRequireLowercase:         def.PasswordRequireLowercase,
		PasswordRequireDigit:             def.PasswordRequireDigit,
		PasswordRequireSymbol:            def.PasswordRequireSymbol,
		MaxFailedLoginAttempts:           def.MaxFailedLoginAttempts,
		LockoutDurationMinutes:           def.LockoutDurationMinutes,
		SessionTTLHours:                  def.SessionTTLHours,
		ElevatedBearerTTLMinutes:         def.ElevatedBearerTTLMinutes,
		RequireMFAForAdmins:              def.RequireMFAForAdmins,
		RequireMFAForAllUsers:            def.RequireMFAForAllUsers,
		AllowMagicLinkLogin:              def.AllowMagicLinkLogin,
		AllowSelfPasswordReset:           def.AllowSelfPasswordReset,
		Require2FAOnElevatedToken:        def.Require2FAOnElevatedToken,
		AdminBatchImportMaxRows:          def.AdminBatchImportMaxRows,
		AdminBatchOpMaxUsers:             def.AdminBatchOpMaxUsers,
		AdminPasswordResetRevokeSessions: def.AdminPasswordResetRevokeSessions,
	})
	if err != nil {
		return def
	}
	out := LoginSecurityPolicy{
		PasswordMinLength:                loaded.PasswordMinLength,
		PasswordRequireUppercase:         loaded.PasswordRequireUppercase,
		PasswordRequireLowercase:         loaded.PasswordRequireLowercase,
		PasswordRequireDigit:             loaded.PasswordRequireDigit,
		PasswordRequireSymbol:            loaded.PasswordRequireSymbol,
		MaxFailedLoginAttempts:           loaded.MaxFailedLoginAttempts,
		LockoutDurationMinutes:           loaded.LockoutDurationMinutes,
		SessionTTLHours:                  loaded.SessionTTLHours,
		ElevatedBearerTTLMinutes:         loaded.ElevatedBearerTTLMinutes,
		RequireMFAForAdmins:              loaded.RequireMFAForAdmins,
		RequireMFAForAllUsers:            loaded.RequireMFAForAllUsers,
		AllowMagicLinkLogin:              loaded.AllowMagicLinkLogin,
		AllowSelfPasswordReset:           loaded.AllowSelfPasswordReset,
		Require2FAOnElevatedToken:        loaded.Require2FAOnElevatedToken,
		AdminBatchImportMaxRows:          loaded.AdminBatchImportMaxRows,
		AdminBatchOpMaxUsers:             loaded.AdminBatchOpMaxUsers,
		AdminPasswordResetRevokeSessions: loaded.AdminPasswordResetRevokeSessions,
	}
	if out.PasswordMinLength < 0 {
		out.PasswordMinLength = def.PasswordMinLength
	}
	if out.LockoutDurationMinutes <= 0 {
		out.LockoutDurationMinutes = def.LockoutDurationMinutes
	}
	if out.SessionTTLHours <= 0 {
		out.SessionTTLHours = def.SessionTTLHours
	}
	if out.ElevatedBearerTTLMinutes <= 0 {
		out.ElevatedBearerTTLMinutes = def.ElevatedBearerTTLMinutes
	}
	if out.AdminBatchImportMaxRows < 10 || out.AdminBatchImportMaxRows > 5000 {
		out.AdminBatchImportMaxRows = def.AdminBatchImportMaxRows
	}
	if out.AdminBatchOpMaxUsers < 1 || out.AdminBatchOpMaxUsers > 500 {
		out.AdminBatchOpMaxUsers = def.AdminBatchOpMaxUsers
	}
	return out
}

// SessionTTL returns the configured interactive session lifetime.
func (p LoginSecurityPolicy) SessionTTL() time.Duration {
	if p.SessionTTLHours <= 0 {
		return 30 * 24 * time.Hour
	}
	return time.Duration(p.SessionTTLHours) * time.Hour
}

// ElevatedTTL returns the configured elevated Bearer session lifetime.
func (p LoginSecurityPolicy) ElevatedTTL() time.Duration {
	if p.ElevatedBearerTTLMinutes <= 0 {
		return 15 * time.Minute
	}
	return time.Duration(p.ElevatedBearerTTLMinutes) * time.Minute
}

// LockoutDuration returns the temporary lockout duration after repeated failed logins.
func (p LoginSecurityPolicy) LockoutDuration() time.Duration {
	if p.LockoutDurationMinutes <= 0 {
		return 15 * time.Minute
	}
	return time.Duration(p.LockoutDurationMinutes) * time.Minute
}

// ValidatePasswordPolicy validates password length and optional character classes.
func ValidatePasswordPolicy(password string, policy LoginSecurityPolicy) bool {
	if policy.PasswordMinLength > 0 && utf8.RuneCountInString(password) < policy.PasswordMinLength {
		return false
	}
	var hasUpper, hasLower, hasDigit, hasSymbol bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSymbol = true
		}
	}
	if policy.PasswordRequireUppercase && !hasUpper {
		return false
	}
	if policy.PasswordRequireLowercase && !hasLower {
		return false
	}
	if policy.PasswordRequireDigit && !hasDigit {
		return false
	}
	if policy.PasswordRequireSymbol && !hasSymbol {
		return false
	}
	return true
}

// LoginSecuritySchema returns the runtimecfg.schemas@1 specification for "security.login".
func LoginSecuritySchema() runtimecfg.SchemaSpec {
	def := DefaultLoginSecurityPolicy()
	minLen, maxLen := 6.0, 128.0
	minAttempts, maxAttempts := 0.0, 100.0
	minLock, maxLock := 1.0, 1440.0
	minSess, maxSess := 1.0, 8760.0
	minElev, maxElev := 1.0, 120.0
	minImport, maxImport := 10.0, 5000.0
	minBatchOp, maxBatchOp := 1.0, 500.0
	return runtimecfg.SchemaSpec{
		Namespace: LoginSecurityNamespace,
		Owner:     "domains.accounts",
		Fields: []runtimecfg.FieldSpec{
			{Key: "passwordMinLength", Type: runtimecfg.TypeInt, Default: def.PasswordMinLength, Min: &minLen, Max: &maxLen, HotReload: true},
			{Key: "passwordRequireUppercase", Type: runtimecfg.TypeBool, Default: def.PasswordRequireUppercase, HotReload: true},
			{Key: "passwordRequireLowercase", Type: runtimecfg.TypeBool, Default: def.PasswordRequireLowercase, HotReload: true},
			{Key: "passwordRequireDigit", Type: runtimecfg.TypeBool, Default: def.PasswordRequireDigit, HotReload: true},
			{Key: "passwordRequireSymbol", Type: runtimecfg.TypeBool, Default: def.PasswordRequireSymbol, HotReload: true},
			{Key: "maxFailedLoginAttempts", Type: runtimecfg.TypeInt, Default: def.MaxFailedLoginAttempts, Min: &minAttempts, Max: &maxAttempts, HotReload: true},
			{Key: "lockoutDurationMinutes", Type: runtimecfg.TypeInt, Default: def.LockoutDurationMinutes, Min: &minLock, Max: &maxLock, HotReload: true},
			{Key: "sessionTtlHours", Type: runtimecfg.TypeInt, Default: def.SessionTTLHours, Min: &minSess, Max: &maxSess, HotReload: true},
			{Key: "elevatedBearerTtlMinutes", Type: runtimecfg.TypeInt, Default: def.ElevatedBearerTTLMinutes, Min: &minElev, Max: &maxElev, HotReload: true},
			{Key: "requireMfaForAdmins", Type: runtimecfg.TypeBool, Default: def.RequireMFAForAdmins, HotReload: true},
			{Key: "requireMfaForAllUsers", Type: runtimecfg.TypeBool, Default: def.RequireMFAForAllUsers, HotReload: true},
			{Key: "allowMagicLinkLogin", Type: runtimecfg.TypeBool, Default: def.AllowMagicLinkLogin, HotReload: true},
			{Key: "allowSelfPasswordReset", Type: runtimecfg.TypeBool, Default: def.AllowSelfPasswordReset, HotReload: true, DescriptionKey: "accounts.cfg_allow_self_password_reset"},
			{Key: "require2faOnElevatedBearer", Type: runtimecfg.TypeBool, Default: def.Require2FAOnElevatedToken, HotReload: true},
			{Key: "adminBatchImportMaxRows", Type: runtimecfg.TypeInt, Default: def.AdminBatchImportMaxRows, Min: &minImport, Max: &maxImport, HotReload: true},
			{Key: "adminBatchOpMaxUsers", Type: runtimecfg.TypeInt, Default: def.AdminBatchOpMaxUsers, Min: &minBatchOp, Max: &maxBatchOp, HotReload: true, DescriptionKey: "accounts.cfg_admin_batch_op_max_users"},
			{Key: "adminPasswordResetRevokeSessions", Type: runtimecfg.TypeBool, Default: def.AdminPasswordResetRevokeSessions, HotReload: true},
		},
	}
}
