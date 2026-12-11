package metrics

import (
	"slices"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

func allowed(s telemetry.Sample) bool {
	switch s.Signal {
	case "http.server":
		return slices.Contains([]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE", "OTHER", "probe"}, s.Operation) &&
			slices.Contains([]string{"ok", "completed", "degraded", "business_failure", "client_error", "server_error", "timeout", "canceled", "panic", "write_error", "encode_error"}, s.Outcome)
	case "http.client":
		return s.Operation == "request" && slices.Contains([]string{"success", "error", "canceled", "timeout", "server_error", "client_error"}, s.Outcome)
	case "database.command":
		return slices.Contains([]string{"startup", "probe", "read", "write", "other", "commit", "abort", "transaction.read", "transaction.write", "transaction.other"}, s.Operation) &&
			slices.Contains([]string{"ok", "error", "canceled", "timeout"}, s.Outcome)
	case "database.pool":
		return s.Operation == "checkout" && slices.Contains([]string{"ok", "error", "timeout", "closed"}, s.Outcome)
	case "mail.delivery":
		return s.Operation == "send" && slices.Contains([]string{"ok", "error", "canceled", "timeout"}, s.Outcome)
	case "dependency.gate":
		return slices.Contains([]string{"limited", "open", "timeout", "failed", "ok", "canceled"}, s.Outcome)
	case "admission.rate":
		return slices.Contains([]string{"login", "register", "mail", "signing", "credentials", "guarded", "interaction", "lookup"}, s.Operation) &&
			slices.Contains([]string{"allowed", "would_rate", "rate", "would_concurrency", "concurrency", "canceled"}, s.Outcome)
	case "admission.origin":
		return slices.Contains([]string{"login", "register", "mail", "signing", "credentials", "guarded", "interaction", "lookup"}, s.Operation) &&
			slices.Contains([]string{"trusted", "absent", "would_cross", "cross"}, s.Outcome)
	case "password.work":
		return slices.Contains([]string{"hash", "compare"}, s.Operation) && slices.Contains([]string{"ok", "mismatch", "error", "canceled", "timeout", "busy"}, s.Outcome)
	case "read.cache":
		return slices.Contains([]string{"hit", "join", "load", "bypass", "unversioned", "shadow_equal", "shadow_different", "shadow_dropped", "superseded", "wait_canceled", "oversize", "error"}, s.Outcome)
	case "storage.confirm":
		return s.Operation == "admit" && slices.Contains([]string{"enqueued", "joined", "direct"}, s.Outcome) ||
			s.Operation == "settle" && slices.Contains([]string{"ok", "error", "canceled", "timeout", "closed", "rejected"}, s.Outcome)
	case "input.work":
		return slices.Contains([]string{"regexp", "dto", "stored_regex", "page", "query_pattern"}, s.Operation) && slices.Contains([]string{"within", "over", "unknown"}, s.Outcome)
	case "audit.delivery":
		return s.Operation == "persist" && slices.Contains([]string{"confirmed", "queued", "capacity", "unconfirmed", "staged"}, s.Outcome)
	case "audit.replay":
		return s.Operation == "replay" && slices.Contains([]string{"confirmed", "error"}, s.Outcome)
	case "http.drain":
		return s.Operation == "shutdown" && s.Outcome == "timeout"
	case "readiness.compare":
		return s.Operation == "check" && slices.Contains([]string{"both_ready", "host_only", "dependencies_only", "neither_ready", "skipped_host_unready"}, s.Outcome)
	case "trace.export":
		return s.Operation == "batch" && exportOutcome(s.Outcome)
	case "datastore.rtt":
		return s.Operation != "" && slices.Contains([]string{"ok", "error"}, s.Outcome)
	case "jobs":
		return s.Operation != "" && slices.Contains([]string{"succeeded", "retry", "manual", "released", "lease_lost", "settle_error", "triggered"}, s.Outcome)
	case "blob.op":
		return slices.Contains([]string{"put", "get", "head", "delete", "copy", "list", "presign", "multipart"}, s.Operation) &&
			slices.Contains([]string{"ok", "error", "fallback", "not_found"}, s.Outcome)
	case "storage.mobility":
		return slices.Contains([]string{"clone", "migrate", "mirror", "scrub", "tier", "inventory", "backup"}, s.Operation) &&
			slices.Contains([]string{"ok", "error", "paused", "canceled"}, s.Outcome)
	case "domainevents.outbox":
		return slices.Contains([]string{"enqueue", "relay"}, s.Operation) &&
			slices.Contains([]string{"ok", "retry", "dead_letter", "error"}, s.Outcome)
	}
	return false
}

func exportOutcome(outcome string) bool {
	return outcome == "ok" || outcome == "error" || outcome == "dropped"
}
