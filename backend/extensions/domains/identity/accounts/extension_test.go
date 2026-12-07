package accounts

// The embedding signatures remain available to callers with default sources.
var (
	_ func(RegistrationDependencies) (Registration, error) = RegisterRegistration
	_ func(PasswordSettings, any) (*Passwords, error)      = nil
)
