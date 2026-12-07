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
			var counts []port.Tally

			genRows, err := countChallengeRetention(ctx, st.Collection(store.ColGeneralEmail), "retention-verification-general", general, asOf)
			if err != nil {
				return nil, err
			}
			counts = append(counts, genRows...)

			facRows, err := countChallengeRetention(ctx, st.Collection(store.ColFactorEmail), "retention-verification-factor", factor, asOf)
			if err != nil {
				return nil, err
			}
			counts = append(counts, facRows...)

			totpRows, err := countTOTPRetention(ctx, st.Collection(store.ColTOTP))
			if err != nil {
				return nil, err
			}
			counts = append(counts, totpRows...)

			return counts, nil
		},
	}
}

func countChallengeRetention(ctx context.Context, col datastore.Collection, group string, ttl time.Duration, asOf time.Time) ([]port.Tally, error) {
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
	out := make([]port.Tally, 0, len(specs))
	for _, s := range specs {
		n, err := col.Count(ctx, s.filter)
		if err != nil {
			return nil, err
		}
		out = append(out, port.Tally{Group: group, Class: s.class, Count: n})
	}
	return out, nil
}

func countTOTPRetention(ctx context.Context, col datastore.Collection) ([]port.Tally, error) {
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
	out := make([]port.Tally, 0, len(specs))
	for _, s := range specs {
		n, err := col.Count(ctx, s.filter)
		if err != nil {
			return nil, err
		}
		out = append(out, port.Tally{Group: group, Class: s.class, Count: n})
	}
	return out, nil
}
