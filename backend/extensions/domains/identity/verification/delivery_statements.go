package verification

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
)

func BindReceiptReview(router datastore.Router) (result api.ReceiptReview, err error) {
	if router == nil {
		return nil, errors.New("domains.verification.delivery-statements requires datastore router")
	}
	return statement.New(router.For(store.OwnerID)), nil
}
