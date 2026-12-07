package api

import "github.com/reina0721/kanri/backend/contracts/infra/fault"

// AccountMissing reports an unresolved or mismatched account. Providers may wrap the reason.
type AccountMissing interface {
	error
	AccountAbsent() bool
}

func IsMissing(err error) (missing bool) {
	defer func() {
		if recover() != nil {
			missing = false
		}
	}()
	reason, ok := fault.As[AccountMissing](err)
	return ok && reason.AccountAbsent()
}
