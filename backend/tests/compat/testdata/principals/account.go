// Package principals binds the real account provider to an isolated test database.
package principals

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	accounts "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type Backend interface {
	Connection() accounts.Connection
	transaction.Transactor
}

type Access struct {
	api.Directory
	api.SessionLock
	api.Roles
	api.Factors
	api.CredentialStore
}

func New(t *testing.T, base Backend) Access {
	t.Helper()
	ports, err := accounts.BindStore(accounts.StoreInputs{Database: base.Connection(), Transactions: base})
	if err != nil {
		t.Fatal(err)
	}
	return Access{
		Directory:       ports.Directory,
		SessionLock:     ports.SessionLock,
		Roles:           ports.Roles,
		Factors:         ports.Factors,
		CredentialStore: ports.Credentials,
	}
}
