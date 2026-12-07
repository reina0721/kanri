package security

type SessionState uint8

const (
	UnknownSession SessionState = iota
	InvalidEmail
	EmailPresent
	EmailAbsent
	EmailReadFailed
	EmailLookupRateLimited
	SessionActive
	TokenMissing
	InvalidSession
	SessionCheckFailed
	LogoutDenied
	LogoutRandomFailed
	LogoutWriteFailed
	LoggedOut
)

type SessionResult struct {
	State             SessionState
	Cause             error `json:"-"`
	HasToken          bool
	RetryAfterSeconds int `json:"-"`
}
