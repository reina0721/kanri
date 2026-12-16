package http

type RegisterRequest struct {
	Email             string  `json:"email"`
	VerificationCode  string  `json:"verificationCode"`
	Password          string  `json:"password"`
	PasswordHint      *string `json:"passwordHint,omitempty"`
	InvitationCode    string  `json:"invitationCode,omitempty"`
	QuizPassToken     string  `json:"quizPassToken,omitempty"`
	Username          string  `json:"username"`
	Nickname          *string `json:"nickname,omitempty"`
	DeviceFingerprint string  `json:"deviceFingerprint,omitempty"`
}

type BootstrapRequest struct {
	Email             string  `json:"email"`
	Password          string  `json:"password"`
	Username          string  `json:"username"`
	Nickname          *string `json:"nickname,omitempty"`
	DeviceFingerprint string  `json:"deviceFingerprint,omitempty"`
}

type AdminCreateUserRequest struct {
	Email              string   `json:"email"`
	Password           string   `json:"password"`
	Username           string   `json:"username"`
	Nickname           *string  `json:"nickname,omitempty"`
	Roles              []string `json:"roles,omitempty"`
	TeamIDs            []string `json:"teamIds,omitempty"`
	TeamRole           string   `json:"teamRole,omitempty"`
	Department         *string  `json:"department,omitempty"`
	JobTitle           *string  `json:"jobTitle,omitempty"`
	MustChangePassword *bool    `json:"mustChangePassword,omitempty"`
}

type LoginRequest struct {
	Email              string `json:"email,omitempty"`
	Identifier         string `json:"identifier,omitempty"`
	Password           string `json:"password"`
	TOTPCode           string `json:"totpCode,omitempty"`
	VerificationCode   string `json:"verificationCode,omitempty"`
	CancelDeactivation bool   `json:"cancelDeactivation,omitempty"`
	DeviceFingerprint  string `json:"deviceFingerprint,omitempty"`
}

type ElevatedBearerRequest struct {
	Password         string `json:"password"`
	VerificationCode string `json:"verificationCode,omitempty"`
}

type MagicLinkVerifyRequest struct {
	Token              string `json:"token"`
	CancelDeactivation bool   `json:"cancelDeactivation,omitempty"`
	DeviceFingerprint  string `json:"deviceFingerprint,omitempty"`
}

type UpdateRegistrationPolicyRequest struct {
	Mode string `json:"mode"`
}

type SubmitEntranceQuizRequest struct {
	Answers map[string]int `json:"answers"`
}

type EntranceQuizQuestionInput struct {
	QuestionID   string   `json:"questionId"`
	Prompt       string   `json:"prompt"`
	Options      []string `json:"options"`
	CorrectIndex int      `json:"correctIndex"`
	Active       bool     `json:"active"`
}

type UpdateEntranceQuizRequest struct {
	Questions []EntranceQuizQuestionInput `json:"questions"`
}

type RequestDeactivationRequest struct {
	Password       string `json:"password"`
	CoolingOffDays int    `json:"coolingOffDays,omitempty"`
}

type CancelDeactivationRequest struct {
	Email             string `json:"email,omitempty"`
	Identifier        string `json:"identifier,omitempty"`
	Password          string `json:"password"`
	DeviceFingerprint string `json:"deviceFingerprint,omitempty"`
}

type MemorializeRequest struct {
	Reason        string `json:"reason,omitempty"`
	CommentPolicy string `json:"commentPolicy,omitempty"`
}

type ChangeEmailRequest struct {
	OldEmail            string `json:"oldEmail"`
	NewEmail            string `json:"newEmail"`
	Password            string `json:"password"`
	OldVerificationCode string `json:"oldVerificationCode"`
	NewVerificationCode string `json:"newVerificationCode"`
}

type ChangePasswordRequest struct {
	OldPassword      string `json:"oldPassword"`
	NewPassword      string `json:"newPassword"`
	VerificationCode string `json:"verificationCode"`
}

type PasswordResetRequest struct {
	Email            string `json:"email"`
	NewPassword      string `json:"newPassword"`
	VerificationCode string `json:"verificationCode"`
}

type SetRestrictionRequest struct {
	State           string  `json:"state"`
	Until           *string `json:"until,omitempty"`
	DurationSeconds *int64  `json:"durationSeconds,omitempty"`
	Reason          string  `json:"reason,omitempty"`
}

type AdminPasswordResetRequest struct {
	NewPassword        string `json:"newPassword"`
	RevokeSessions     *bool  `json:"revokeSessions,omitempty"`
	MustChangePassword *bool  `json:"mustChangePassword,omitempty"`
}

type AdminChangeEmailRequest struct {
	Email          string `json:"email"`
	RevokeSessions *bool  `json:"revokeSessions,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

type ForcedPasswordChangeRequest struct {
	ChangeToken string `json:"changeToken"`
	NewPassword string `json:"newPassword"`
}

type BulkRestrictionRequest struct {
	UIDs      []int64 `json:"uids"`
	Action    string  `json:"action"`
	Reason    string  `json:"reason,omitempty"`
	ExpiresAt *string `json:"expiresAt,omitempty"`
}

type BulkUnlockRequest struct {
	UIDs []int64 `json:"uids"`
}

type SoftDeleteUserRequest struct {
	Reason string `json:"reason,omitempty"`
}

type HardDeleteUserRequest struct {
	Reason          string `json:"reason,omitempty"`
	ConfirmUsername string `json:"confirmUsername,omitempty"`
}

type BulkSoftDeleteRequest struct {
	UIDs   []int64 `json:"uids"`
	Reason string  `json:"reason,omitempty"`
}

type BulkRestoreRequest struct {
	UIDs []int64 `json:"uids"`
}

type BulkPurgeRequest struct {
	UIDs          []int64 `json:"uids"`
	Reason        string  `json:"reason,omitempty"`
	ConfirmPhrase string  `json:"confirmPhrase"`
}

type PurgeExpiredRecycleBinRequest struct {
	Reason        string `json:"reason,omitempty"`
	ConfirmPhrase string `json:"confirmPhrase"`
}

type BulkDeleteImpactRequest struct {
	UIDs []int64 `json:"uids"`
}
