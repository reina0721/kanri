package maintenance

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

func Retention(handle datastore.Handle, general, factor time.Duration, invalid error) port.Retention {
	return port.Retention{
		ID:       "verification",
		Version:  1,
		Validate: func() error { return invalid },
		Count: func(ctx context.Context, asOf time.Time) ([]port.Tally, error) {
			if handle == nil {
				return nil, datastore.ErrUnavailable
			}
			st, err := handle.Store()
			if err != nil {
				return nil, err
			}
			genRows, genOps := buildChallengeRetentionOps(store.ColGeneralEmail, "retention-verification-general", general, asOf)
			facRows, facOps := buildChallengeRetentionOps(store.ColFactorEmail, "retention-verification-factor", factor, asOf)
			totpRows, totpOps := buildTOTPRetentionOps(store.ColTOTP)

			allOps := make([]datastore.ReadOp, 0, len(genOps)+len(facOps)+len(totpOps))
			allOps = append(allOps, genOps...)
			allOps = append(allOps, facOps...)
			allOps = append(allOps, totpOps...)
			if err := datastore.ExecuteReadBatch(ctx, st, allOps); err != nil {
				return nil, err
			}

			counts := make([]port.Tally, 0, len(genRows)+len(facRows)+len(totpRows))
			counts = append(counts, genRows...)
			counts = append(counts, facRows...)
			counts = append(counts, totpRows...)
			return counts, nil
		},
	}
}

func buildChallengeRetentionOps(collection, group string, ttl time.Duration, asOf time.Time) ([]port.Tally, []datastore.ReadOp) {
	y, m, d := asOf.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, asOf.Location()).UnixMilli()
	cutoff := asOf.Add(-ttl).UnixMilli()

	used := datastore.Eq("used", true)
	unused := datastore.Eq("used", false)
	hasDate := datastore.Ne("verificationCreatedDate", nil)
	expired := datastore.And(unused, hasDate, datastore.Lt("verificationCreatedDate", cutoff))
	codePresent := datastore.And(datastore.Ne("verificationCode", nil), datastore.Ne("verificationCode", ""))

	specs := []struct {
		class  string
		filter datastore.Filter
	}{
		{"records", datastore.All()},
		{"used", used},
		{"expiredUnused", expired},
		{"unusedInsideTTL", datastore.And(unused, hasDate, datastore.Gte("verificationCreatedDate", cutoff))},
		{"unclassified", datastore.Or(datastore.Eq("used", nil), datastore.Eq("verificationCreatedDate", nil))},
		{"usedWithCode", datastore.And(used, codePresent)},
		{"expiredWithCode", datastore.And(expired, codePresent)},
		{"createQuotaToday", datastore.And(unused, datastore.Gt("totalCreateTimesToday", 0), datastore.Gte("verificationCreatedDate", day))},
		{"attemptQuotaToday", datastore.And(unused, datastore.Gt("totalVerifierTimesToday", 0), datastore.Or(
			datastore.Gte("lastVerifierAttemptDate", day),
			datastore.And(datastore.Eq("lastVerifierAttemptDate", nil), datastore.Gte("verificationCreatedDate", day)),
		))},
		{"unknownAttemptTime", datastore.And(datastore.Eq("lastVerifierAttemptDate", nil), datastore.Eq("verificationCreatedDate", nil))},
	}
	out := make([]port.Tally, len(specs))
	ops := make([]datastore.ReadOp, len(specs))
	for i, s := range specs {
		out[i] = port.Tally{Group: group, Class: s.class}
		ops[i] = datastore.CountOp(collection, s.filter, &out[i].Count)
	}
	return out, ops
}

func buildTOTPRetentionOps(collection string) ([]port.Tally, []datastore.ReadOp) {
	const group = "retention-verification-totp"
	specs := []struct {
		class  string
		filter datastore.Filter
	}{
		{"records", datastore.All()},
		{"enabled", datastore.Eq("enabled", true)},
		{"pending", datastore.Eq("enabled", false)},
		{"stateUnknown", datastore.Eq("enabled", nil)},
		{"secretPresent", datastore.And(datastore.Ne("secret", nil), datastore.Ne("secret", ""))},
		{"uriPresent", datastore.And(datastore.Ne("otpAuth", nil), datastore.Ne("otpAuth", ""))},
		{"backupMaterialPresent", datastore.And(datastore.Ne("backupCodeHash", nil), datastore.IsType("backupCodeHash", datastore.ValueArray))},
		{"recoveryMaterialPresent", datastore.And(datastore.Ne("recoveryCodeHash", nil), datastore.Ne("recoveryCodeHash", ""))},
	}
	out := make([]port.Tally, len(specs))
	ops := make([]datastore.ReadOp, len(specs))
	for i, s := range specs {
		out[i] = port.Tally{Group: group, Class: s.class}
		ops[i] = datastore.CountOp(collection, s.filter, &out[i].Count)
	}
	return out, ops
}
