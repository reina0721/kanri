package accounts

import (
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type RetentionInputs struct {
	Connection dbconn.Connection
	Reports    port.RetentionSink
}

func RegisterRetention(in RetentionInputs) error {
	return in.Reports.AddReport(storage.Retention(in.Connection))
}
