package credentials

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const LoginSecurityNamespace = "security.login"

// LoginSecurityPolicy holds console-editable authentication, provisioning, and lifecycle policies.
type LoginSecurityPolicy struct {
	PasswordMinLength                 int
	PasswordRequireUppercase          bool
	PasswordRequireLowercase          bool
	PasswordRequireDigit              bool
	PasswordRequireSymbol             bool
	MaxFailedLoginAttempts            int
	LockoutDurationMinutes            int
	SessionTTLHours                   int
	ElevatedBearerTTLMinutes          int
	RequireMFAForAdmins               bool
	RequireMFAForAllUsers             bool
	AllowMagicLinkLogin               bool
	AllowSelfPasswordReset            bool
	Require2FAOnElevatedToken         bool
	AdminBatchImportMaxRows            int
	AdminBatchOpMaxUsers               int
	AdminBatchPurgeMaxUsers            int
	AdminPasswordResetRevokeSessions   bool
	DefaultUserRoles                   []string
	DefaultTeamIDs                     []string
	RequireTeamOnAdminCreate           bool
	AllowAdminHardDelete               bool
	RequireSoftDeleteBeforeHardDelete  bool
	SoftDeleteRetentionDays            int
	SoftDeleteAutoPurgeEnabled         bool
	SoftDeleteRevokeSyncClients        bool
	SoftDeleteRemoteWipeSyncClients    bool
	SoftDeleteRevokeUserShares         bool
	RequirePasswordChangeOnAdminCreate bool
	RequirePasswordChangeOnAdminReset  bool
	PasswordMaxAgeDays                 int
	DeactivationCoolingOffDefaultDays        int
	DeactivationCoolingOffMinDays            int
	DeactivationCoolingOffMaxDays            int
	RequireEmailVerificationOnPasswordChange bool
	RequireMFAOnPasswordChange               bool
}

type loginSecurityJSON struct {
	PasswordMinLength                        int      `json:"passwordMinLength"`
	PasswordRequireUppercase                 bool     `json:"passwordRequireUppercase"`
	PasswordRequireLowercase                 bool     `json:"passwordRequireLowercase"`
	PasswordRequireDigit                     bool     `json:"passwordRequireDigit"`
	PasswordRequireSymbol                    bool     `json:"passwordRequireSymbol"`
	MaxFailedLoginAttempts                   int      `json:"maxFailedLoginAttempts"`
	LockoutDurationMinutes                   int      `json:"lockoutDurationMinutes"`
	SessionTTLHours                          int      `json:"sessionTtlHours"`
	ElevatedBearerTTLMinutes                 int      `json:"elevatedBearerTtlMinutes"`
	RequireMFAForAdmins                      bool     `json:"requireMfaForAdmins"`
	RequireMFAForAllUsers                    bool     `json:"requireMfaForAllUsers"`
	AllowMagicLinkLogin                      bool     `json:"allowMagicLinkLogin"`
	AllowSelfPasswordReset                   bool     `json:"allowSelfPasswordReset"`
	Require2FAOnElevatedToken                bool     `json:"require2faOnElevatedBearer"`
	AdminBatchImportMaxRows                  int      `json:"adminBatchImportMaxRows"`
	AdminBatchOpMaxUsers                     int      `json:"adminBatchOpMaxUsers"`
	AdminBatchPurgeMaxUsers                  int      `json:"adminBatchPurgeMaxUsers"`
	AdminPasswordResetRevokeSessions         bool     `json:"adminPasswordResetRevokeSessions"`
	DefaultUserRoles                         []string `json:"defaultUserRoles"`
	DefaultTeamIDs                           []string `json:"defaultTeamIds"`
	RequireTeamOnAdminCreate                 bool     `json:"requireTeamOnAdminCreate"`
	AllowAdminHardDelete                     bool     `json:"allowAdminHardDelete"`
	RequireSoftDeleteBeforeHardDelete        bool     `json:"requireSoftDeleteBeforeHardDelete"`
	SoftDeleteRetentionDays                  int      `json:"softDeleteRetentionDays"`
	SoftDeleteAutoPurgeEnabled               bool     `json:"softDeleteAutoPurgeEnabled"`
	SoftDeleteRevokeSyncClients              bool     `json:"softDeleteRevokeSyncClients"`
	SoftDeleteRemoteWipeSyncClients          bool     `json:"softDeleteRemoteWipeSyncClients"`
	SoftDeleteRevokeUserShares               bool     `json:"softDeleteRevokeUserShares"`
	RequirePasswordChangeOnAdminCreate       bool     `json:"requirePasswordChangeOnAdminCreate"`
	RequirePasswordChangeOnAdminReset        bool     `json:"requirePasswordChangeOnAdminReset"`
	PasswordMaxAgeDays                       int      `json:"passwordMaxAgeDays"`
	DeactivationCoolingOffDefaultDays        int      `json:"deactivationCoolingOffDefaultDays"`
	DeactivationCoolingOffMinDays            int      `json:"deactivationCoolingOffMinDays"`
	DeactivationCoolingOffMaxDays            int      `json:"deactivationCoolingOffMaxDays"`
	RequireEmailVerificationOnPasswordChange bool     `json:"requireEmailVerificationOnPasswordChange"`
	RequireMFAOnPasswordChange               bool     `json:"requireMfaOnPasswordChange"`
}

// DefaultLoginSecurityPolicy returns balanced defaults for namespace "security.login".
func DefaultLoginSecurityPolicy() LoginSecurityPolicy {
	return LoginSecurityPolicy{
		PasswordMinLength:                 8,
		PasswordRequireUppercase:          false,
		PasswordRequireLowercase:          false,
		PasswordRequireDigit:              false,
		PasswordRequireSymbol:             false,
		MaxFailedLoginAttempts:            10,
		LockoutDurationMinutes:            15,
		SessionTTLHours:                   720,
		ElevatedBearerTTLMinutes:          15,
		RequireMFAForAdmins:               false,
		RequireMFAForAllUsers:             false,
		AllowMagicLinkLogin:               true,
		AllowSelfPasswordReset:            true,
		Require2FAOnElevatedToken:         false,
		AdminBatchImportMaxRows:            500,
		AdminBatchOpMaxUsers:               100,
		AdminBatchPurgeMaxUsers:            50,
		AdminPasswordResetRevokeSessions:   true,
		DefaultUserRoles:                   []string{"user"},
		DefaultTeamIDs:                     []string{},
		RequireTeamOnAdminCreate:           false,
		AllowAdminHardDelete:               true,
		RequireSoftDeleteBeforeHardDelete:  true,
		SoftDeleteRetentionDays:            30,
		SoftDeleteAutoPurgeEnabled:         false,
		SoftDeleteRevokeSyncClients:        true,
		SoftDeleteRemoteWipeSyncClients:    false,
		SoftDeleteRevokeUserShares:         true,
		RequirePasswordChangeOnAdminCreate: false,
		RequirePasswordChangeOnAdminReset:  true,
		PasswordMaxAgeDays:                 0,
		DeactivationCoolingOffDefaultDays:        14,
		DeactivationCoolingOffMinDays:            7,
		DeactivationCoolingOffMaxDays:            30,
		RequireEmailVerificationOnPasswordChange: false,
		RequireMFAOnPasswordChange:               true,
	}
}

func normalizeStringList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, raw := range items {
		if v := strings.TrimSpace(raw); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// LoadLoginSecurityPolicy overlays persisted "security.login" settings onto defaults.
func LoadLoginSecurityPolicy(ctx context.Context, reader runtimecfg.Reader) LoginSecurityPolicy {
	def := DefaultLoginSecurityPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, LoginSecurityNamespace, loginSecurityJSON{
		PasswordMinLength:                 def.PasswordMinLength,
		PasswordRequireUppercase:          def.PasswordRequireUppercase,
		PasswordRequireLowercase:          def.PasswordRequireLowercase,
		PasswordRequireDigit:              def.PasswordRequireDigit,
		PasswordRequireSymbol:             def.PasswordRequireSymbol,
		MaxFailedLoginAttempts:            def.MaxFailedLoginAttempts,
		LockoutDurationMinutes:            def.LockoutDurationMinutes,
		SessionTTLHours:                   def.SessionTTLHours,
		ElevatedBearerTTLMinutes:          def.ElevatedBearerTTLMinutes,
		RequireMFAForAdmins:               def.RequireMFAForAdmins,
		RequireMFAForAllUsers:             def.RequireMFAForAllUsers,
		AllowMagicLinkLogin:               def.AllowMagicLinkLogin,
		AllowSelfPasswordReset:            def.AllowSelfPasswordReset,
		Require2FAOnElevatedToken:         def.Require2FAOnElevatedToken,
		AdminBatchImportMaxRows:            def.AdminBatchImportMaxRows,
		AdminBatchOpMaxUsers:               def.AdminBatchOpMaxUsers,
		AdminBatchPurgeMaxUsers:            def.AdminBatchPurgeMaxUsers,
		AdminPasswordResetRevokeSessions:   def.AdminPasswordResetRevokeSessions,
		DefaultUserRoles:                   slices.Clone(def.DefaultUserRoles),
		DefaultTeamIDs:                     slices.Clone(def.DefaultTeamIDs),
		RequireTeamOnAdminCreate:           def.RequireTeamOnAdminCreate,
		AllowAdminHardDelete:               def.AllowAdminHardDelete,
		RequireSoftDeleteBeforeHardDelete:  def.RequireSoftDeleteBeforeHardDelete,
		SoftDeleteRetentionDays:            def.SoftDeleteRetentionDays,
		SoftDeleteAutoPurgeEnabled:         def.SoftDeleteAutoPurgeEnabled,
		SoftDeleteRevokeSyncClients:        def.SoftDeleteRevokeSyncClients,
		SoftDeleteRemoteWipeSyncClients:    def.SoftDeleteRemoteWipeSyncClients,
		SoftDeleteRevokeUserShares:         def.SoftDeleteRevokeUserShares,
		RequirePasswordChangeOnAdminCreate: def.RequirePasswordChangeOnAdminCreate,
		RequirePasswordChangeOnAdminReset:  def.RequirePasswordChangeOnAdminReset,
		PasswordMaxAgeDays:                 def.PasswordMaxAgeDays,
		DeactivationCoolingOffDefaultDays:        def.DeactivationCoolingOffDefaultDays,
		DeactivationCoolingOffMinDays:            def.DeactivationCoolingOffMinDays,
		DeactivationCoolingOffMaxDays:            def.DeactivationCoolingOffMaxDays,
		RequireEmailVerificationOnPasswordChange: def.RequireEmailVerificationOnPasswordChange,
		RequireMFAOnPasswordChange:               def.RequireMFAOnPasswordChange,
	})
	if err != nil {
		return def
	}
	out := LoginSecurityPolicy{
		PasswordMinLength:                        loaded.PasswordMinLength,
		PasswordRequireUppercase:                 loaded.PasswordRequireUppercase,
		PasswordRequireLowercase:                 loaded.PasswordRequireLowercase,
		PasswordRequireDigit:                     loaded.PasswordRequireDigit,
		PasswordRequireSymbol:                    loaded.PasswordRequireSymbol,
		MaxFailedLoginAttempts:                   loaded.MaxFailedLoginAttempts,
		LockoutDurationMinutes:                   loaded.LockoutDurationMinutes,
		SessionTTLHours:                          loaded.SessionTTLHours,
		ElevatedBearerTTLMinutes:                 loaded.ElevatedBearerTTLMinutes,
		RequireMFAForAdmins:                      loaded.RequireMFAForAdmins,
		RequireMFAForAllUsers:                    loaded.RequireMFAForAllUsers,
		AllowMagicLinkLogin:                      loaded.AllowMagicLinkLogin,
		AllowSelfPasswordReset:                   loaded.AllowSelfPasswordReset,
		Require2FAOnElevatedToken:                loaded.Require2FAOnElevatedToken,
		AdminBatchImportMaxRows:                  loaded.AdminBatchImportMaxRows,
		AdminBatchOpMaxUsers:                     loaded.AdminBatchOpMaxUsers,
		AdminBatchPurgeMaxUsers:                  loaded.AdminBatchPurgeMaxUsers,
		AdminPasswordResetRevokeSessions:         loaded.AdminPasswordResetRevokeSessions,
		DefaultUserRoles:                         normalizeStringList(loaded.DefaultUserRoles),
		DefaultTeamIDs:                           normalizeStringList(loaded.DefaultTeamIDs),
		RequireTeamOnAdminCreate:                 loaded.RequireTeamOnAdminCreate,
		AllowAdminHardDelete:                     loaded.AllowAdminHardDelete,
		RequireSoftDeleteBeforeHardDelete:        loaded.RequireSoftDeleteBeforeHardDelete,
		SoftDeleteRetentionDays:                  loaded.SoftDeleteRetentionDays,
		SoftDeleteAutoPurgeEnabled:               loaded.SoftDeleteAutoPurgeEnabled,
		SoftDeleteRevokeSyncClients:              loaded.SoftDeleteRevokeSyncClients,
		SoftDeleteRemoteWipeSyncClients:          loaded.SoftDeleteRemoteWipeSyncClients,
		SoftDeleteRevokeUserShares:               loaded.SoftDeleteRevokeUserShares,
		RequirePasswordChangeOnAdminCreate:       loaded.RequirePasswordChangeOnAdminCreate,
		RequirePasswordChangeOnAdminReset:        loaded.RequirePasswordChangeOnAdminReset,
		PasswordMaxAgeDays:                       loaded.PasswordMaxAgeDays,
		DeactivationCoolingOffDefaultDays:        loaded.DeactivationCoolingOffDefaultDays,
		DeactivationCoolingOffMinDays:            loaded.DeactivationCoolingOffMinDays,
		DeactivationCoolingOffMaxDays:            loaded.DeactivationCoolingOffMaxDays,
		RequireEmailVerificationOnPasswordChange: loaded.RequireEmailVerificationOnPasswordChange,
		RequireMFAOnPasswordChange:               loaded.RequireMFAOnPasswordChange,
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
	if out.AdminBatchPurgeMaxUsers < 1 || out.AdminBatchPurgeMaxUsers > 200 {
		out.AdminBatchPurgeMaxUsers = def.AdminBatchPurgeMaxUsers
	}
	if out.PasswordMaxAgeDays < 0 || out.PasswordMaxAgeDays > 3650 {
		out.PasswordMaxAgeDays = def.PasswordMaxAgeDays
	}
	if len(out.DefaultUserRoles) == 0 {
		out.DefaultUserRoles = slices.Clone(def.DefaultUserRoles)
	}
	if out.SoftDeleteRetentionDays < 0 || out.SoftDeleteRetentionDays > 3650 {
		out.SoftDeleteRetentionDays = def.SoftDeleteRetentionDays
	}
	if out.DeactivationCoolingOffMinDays < 1 || out.DeactivationCoolingOffMinDays > 90 {
		out.DeactivationCoolingOffMinDays = def.DeactivationCoolingOffMinDays
	}
	if out.DeactivationCoolingOffMaxDays < out.DeactivationCoolingOffMinDays || out.DeactivationCoolingOffMaxDays > 365 {
		out.DeactivationCoolingOffMaxDays = max(def.DeactivationCoolingOffMaxDays, out.DeactivationCoolingOffMinDays)
	}
	if out.DeactivationCoolingOffDefaultDays < out.DeactivationCoolingOffMinDays || out.DeactivationCoolingOffDefaultDays > out.DeactivationCoolingOffMaxDays {
		out.DeactivationCoolingOffDefaultDays = out.DeactivationCoolingOffMinDays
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
	minBatchPurge, maxBatchPurge := 1.0, 200.0
	minRetention, maxRetention := 0.0, 3650.0
	minCool, maxCool := 1.0, 90.0
	maxCoolUpper := 365.0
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
			{Key: "adminBatchPurgeMaxUsers", Type: runtimecfg.TypeInt, Default: def.AdminBatchPurgeMaxUsers, Min: &minBatchPurge, Max: &maxBatchPurge, HotReload: true, DescriptionKey: "accounts.cfg_admin_batch_purge_max_users"},
			{Key: "adminPasswordResetRevokeSessions", Type: runtimecfg.TypeBool, Default: def.AdminPasswordResetRevokeSessions, HotReload: true},
			{Key: "requirePasswordChangeOnAdminCreate", Type: runtimecfg.TypeBool, Default: def.RequirePasswordChangeOnAdminCreate, HotReload: true, DescriptionKey: "accounts.cfg_require_password_change_on_admin_create"},
			{Key: "requirePasswordChangeOnAdminReset", Type: runtimecfg.TypeBool, Default: def.RequirePasswordChangeOnAdminReset, HotReload: true, DescriptionKey: "accounts.cfg_require_password_change_on_admin_reset"},
			{Key: "passwordMaxAgeDays", Type: runtimecfg.TypeInt, Default: def.PasswordMaxAgeDays, Min: &minRetention, Max: &maxRetention, HotReload: true, DescriptionKey: "accounts.cfg_password_max_age_days"},
			{Key: "defaultUserRoles", Type: runtimecfg.TypeStringList, Default: def.DefaultUserRoles, HotReload: true, DescriptionKey: "accounts.cfg_default_user_roles"},
			{Key: "defaultTeamIds", Type: runtimecfg.TypeStringList, Default: def.DefaultTeamIDs, HotReload: true, DescriptionKey: "accounts.cfg_default_team_ids"},
			{Key: "requireTeamOnAdminCreate", Type: runtimecfg.TypeBool, Default: def.RequireTeamOnAdminCreate, HotReload: true, DescriptionKey: "accounts.cfg_require_team_on_admin_create"},
			{Key: "allowAdminHardDelete", Type: runtimecfg.TypeBool, Default: def.AllowAdminHardDelete, HotReload: true, DescriptionKey: "accounts.cfg_allow_admin_hard_delete"},
			{Key: "requireSoftDeleteBeforeHardDelete", Type: runtimecfg.TypeBool, Default: def.RequireSoftDeleteBeforeHardDelete, HotReload: true, DescriptionKey: "accounts.cfg_require_soft_delete_before_hard_delete"},
			{Key: "softDeleteRetentionDays", Type: runtimecfg.TypeInt, Default: def.SoftDeleteRetentionDays, Min: &minRetention, Max: &maxRetention, HotReload: true, DescriptionKey: "accounts.cfg_soft_delete_retention_days"},
			{Key: "softDeleteAutoPurgeEnabled", Type: runtimecfg.TypeBool, Default: def.SoftDeleteAutoPurgeEnabled, HotReload: true, DescriptionKey: "accounts.cfg_soft_delete_auto_purge_enabled"},
			{Key: "softDeleteRevokeSyncClients", Type: runtimecfg.TypeBool, Default: def.SoftDeleteRevokeSyncClients, HotReload: true, DescriptionKey: "accounts.cfg_soft_delete_revoke_sync_clients"},
			{Key: "softDeleteRemoteWipeSyncClients", Type: runtimecfg.TypeBool, Default: def.SoftDeleteRemoteWipeSyncClients, HotReload: true, DescriptionKey: "accounts.cfg_soft_delete_remote_wipe_sync_clients"},
			{Key: "softDeleteRevokeUserShares", Type: runtimecfg.TypeBool, Default: def.SoftDeleteRevokeUserShares, HotReload: true, DescriptionKey: "accounts.cfg_soft_delete_revoke_user_shares"},
			{Key: "deactivationCoolingOffDefaultDays", Type: runtimecfg.TypeInt, Default: def.DeactivationCoolingOffDefaultDays, Min: &minCool, Max: &maxCool, HotReload: true, DescriptionKey: "accounts.cfg_deactivation_cooling_off_default_days"},
			{Key: "deactivationCoolingOffMinDays", Type: runtimecfg.TypeInt, Default: def.DeactivationCoolingOffMinDays, Min: &minCool, Max: &maxCool, HotReload: true, DescriptionKey: "accounts.cfg_deactivation_cooling_off_min_days"},
			{Key: "deactivationCoolingOffMaxDays", Type: runtimecfg.TypeInt, Default: def.DeactivationCoolingOffMaxDays, Min: &minCool, Max: &maxCoolUpper, HotReload: true, DescriptionKey: "accounts.cfg_deactivation_cooling_off_max_days"},
			{Key: "requireEmailVerificationOnPasswordChange", Type: runtimecfg.TypeBool, Default: def.RequireEmailVerificationOnPasswordChange, HotReload: true, DescriptionKey: "accounts.cfg_require_email_verification_on_password_change"},
			{Key: "requireMfaOnPasswordChange", Type: runtimecfg.TypeBool, Default: def.RequireMFAOnPasswordChange, HotReload: true, DescriptionKey: "accounts.cfg_require_mfa_on_password_change"},
		},
	}
}
