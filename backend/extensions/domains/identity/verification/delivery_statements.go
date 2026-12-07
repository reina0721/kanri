package verification

import (
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
)

func BindReceiptReview(db Connection) (result api.ReceiptReview, err error) {
	return statement.New(db), nil
}
