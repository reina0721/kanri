package maintenance

import (
	"context"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"time"
)

func Retention(conn dbconn.Connection, general, factor time.Duration, invalid error) port.Retention {
	reader := dbconn.NewReader(conn)
	return port.Retention{ID: "verification", Version: 1, Validate: func() error { return invalid }, Count: func(ctx context.Context, asOf time.Time) ([]port.Tally, error) {
		var counts []port.Tally
		for _, view := range []struct {
			name       string
			conditions bson.M
		}{
			{name: "retention-verification-general", conditions: challengeCounts(general)(asOf)},
			{name: "retention-verification-factor", conditions: challengeCounts(factor)(asOf)},
			{name: "retention-verification-totp", conditions: bson.M{"records": true, "enabled": "$enabled", "pending": "$pending", "stateUnknown": "$stateUnknown", "secretPresent": "$secretPresent", "uriPresent": "$uriPresent", "backupMaterialPresent": "$backupMaterialPresent", "recoveryMaterialPresent": "$recoveryMaterialPresent"}},
		} {
			rows, err := reader.CountMongoView(ctx, view.name, view.conditions)
			if err != nil {
				return nil, err
			}
			counts = append(counts, rows...)
		}
		return counts, nil
	}}
}
func challengeCounts(ttl time.Duration) func(time.Time) bson.M {
	return func(now time.Time) bson.M {
		y, m, d := now.Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli()
		cutoff := now.Add(-ttl).UnixMilli()
		and := func(parts ...any) bson.M { return bson.M{"$and": parts} }
		cmp := func(op string, a, b any) bson.M { return bson.M{op: bson.A{a, b}} }
		used := cmp("$eq", "$used", true)
		unused := cmp("$eq", "$used", false)
		dates := cmp("$ne", "$issuedMs", nil)
		expired := and(unused, dates, cmp("$lt", "$issuedMs", cutoff))
		return bson.M{
			"records": true,
			"used":    used, "expiredUnused": expired,
			"unusedInsideTTL": and(unused, dates, cmp("$gte", "$issuedMs", cutoff)),
			"unclassified":    bson.M{"$or": bson.A{cmp("$eq", "$used", nil), cmp("$eq", "$issuedMs", nil)}},
			"usedWithCode":    and(used, "$codePresent"), "expiredWithCode": and(expired, "$codePresent"),
			"createQuotaToday":     and(unused, "$sendsPositive", cmp("$gte", "$issuedMs", day)),
			"attemptQuotaToday":    and(unused, "$attemptsPositive", cmp("$gte", "$attemptMs", day)),
			"attemptUsesIssueTime": "$usesIssueTime", "unknownAttemptTime": cmp("$eq", "$attemptMs", nil),
		}
	}
}
