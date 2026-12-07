package pool

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/operation"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func commandMonitor(observer telemetry.Observer) *event.CommandMonitor {
	record := func(ctx context.Context, finished event.CommandFinishedEvent, outcome string) {
		observer.Record(ctx, telemetry.Sample{Signal: "database.command", Operation: commandClass(ctx, finished.CommandName),
			Outcome: outcome, Duration: finished.Duration})
	}
	return &event.CommandMonitor{
		Succeeded: func(ctx context.Context, e *event.CommandSucceededEvent) { record(ctx, e.CommandFinishedEvent, "ok") },
		Failed: func(ctx context.Context, e *event.CommandFailedEvent) {
			outcome := "error"
			switch ctx.Err() {
			case context.Canceled:
				outcome = "canceled"
			case context.DeadlineExceeded:
				outcome = "timeout"
			}
			record(ctx, e.CommandFinishedEvent, outcome)
		},
	}
}

func commandClass(ctx context.Context, name string) string {
	if info, ok := operation.From(ctx); ok && info.Owner == "system.database.pool" && (info.Name == "probe" || info.Name == "startup") {
		return info.Name
	}
	group := "other"
	switch name {
	case "commitTransaction":
		return "commit"
	case "abortTransaction":
		return "abort"
	case "find", "getMore", "aggregate", "count", "distinct":
		group = "read"
	case "insert", "update", "delete", "findAndModify", "bulkWrite":
		group = "write"
	}
	if session := mongo.SessionFromContext(ctx); session != nil && session.TransactionRunning() {
		return "transaction." + group
	}
	return group
}

func checkoutMonitor(observer telemetry.Observer) *event.PoolMonitor {
	return &event.PoolMonitor{Event: func(e *event.PoolEvent) {
		// Driver pool events have no request context or owning HTTP operation.
		ctx := context.Background()
		outcome := "ok"
		switch e.Type {
		case event.ConnectionCheckedIn:
			observer.Active(ctx, "database.checkout", -1)
			return
		case event.ConnectionCheckedOut:
			observer.Active(ctx, "database.checkout", 1)
		case event.ConnectionCheckOutFailed:
			switch e.Reason {
			case event.ReasonTimedOut:
				outcome = "timeout"
			case event.ReasonPoolClosed:
				outcome = "closed"
			default:
				outcome = "error"
			}
		default:
			return
		}
		observer.Record(ctx, telemetry.Sample{Signal: "database.pool", Operation: "checkout", Outcome: outcome, Duration: e.Duration})
	}}
}
