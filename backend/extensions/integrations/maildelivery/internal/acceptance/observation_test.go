package acceptance

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type smtpRecorder struct {
	telemetry.Observer
	starts, ends int
	lastError    error
	sample       telemetry.Sample
	source       operation.Info
}

func (r *smtpRecorder) Start(ctx context.Context, name string) (context.Context, func(error)) {
	if name != "mail.delivery" {
		panic("unexpected SMTP span")
	}
	r.starts++
	return ctx, func(e error) { r.ends++; r.lastError = e }
}
func (r *smtpRecorder) Record(ctx context.Context, s telemetry.Sample) {
	r.sample = s
	r.source, _ = operation.From(ctx)
}

func (r *smtpRecorder) check(t *testing.T, count int, result string) {
	t.Helper()
	if r.starts != count || r.ends != count || r.sample.Signal != "mail.delivery" || r.sample.Operation != "send" ||
		r.sample.Outcome != result || r.sample.Duration < 0 || (r.lastError == nil) != (result == "ok") {
		t.Fatalf("unexpected SMTP observation count=%d/%d outcome=%s", r.starts, r.ends, r.sample.Outcome)
	}
	if r.lastError != nil && r.lastError.Error() != "SMTP delivery failed" && r.lastError != context.Canceled && r.lastError != context.DeadlineExceeded {
		t.Fatal("SMTP observer received a raw upstream or input error")
	}
}
