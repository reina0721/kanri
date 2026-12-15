package api

import "github.com/reina0721/kanri/backend/contracts/infra/fault"

// AccountMissing reports an unresolved or mismatched account. Providers may wrap the reason.
type AccountMissing interface {
	error
	AccountAbsent() bool
}

type accountMissingErr struct{}

func (accountMissingErr) Error() string       { return "account not found" }
func (accountMissingErr) AccountAbsent() bool { return true }

// MissingError returns a canonical AccountMissing sentinel error.
func MissingError() error { return accountMissingErr{} }

func IsMissing(err error) (missing bool) {
	defer func() {
		if recover() != nil {
			missing = false
		}
	}()
	reason, ok := fault.As[AccountMissing](err)
	return ok && reason.AccountAbsent()
}
