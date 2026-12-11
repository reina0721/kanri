package siem

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/influxdata/go-syslog/v3/rfc5424"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
)

const (
	// RFC 5424 security/authorization facility (10 = authpriv):
	// info = 10*8 + 6 = 86, warning = 10*8 + 4 = 84, error = 10*8 + 3 = 83.
	priAuthInfo    uint8 = 86
	priAuthWarning uint8 = 84
	priAuthErr     uint8 = 83
)

func syslogPriority(outcome string) uint8 {
	switch audit.Outcome(outcome) {
	case audit.Denied:
		return priAuthWarning
	case audit.Failed, audit.Unconfirmed:
		return priAuthErr
	default:
		return priAuthInfo
	}
}

func cefSeverity(outcome string) int {
	switch audit.Outcome(outcome) {
	case audit.Denied:
		return 6
	case audit.Failed, audit.Unconfirmed:
		return 7
	default:
		return 3
	}
}

// FormatRFC5424 builds a canonical RFC 5424 syslog message using github.com/influxdata/go-syslog/v3/rfc5424.
func FormatRFC5424(fact audit.Fact, hostname string) string {
	host := strings.TrimSpace(hostname)
	if host == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			host = strings.TrimSpace(h)
		} else {
			host = "kanri"
		}
	}
	// RFC 5424 HOSTNAME allows printable ASCII without whitespace (<= 255 chars).
	host = sanitizeSyslogToken(host, 255, "kanri")
	msgID := sanitizeSyslogToken(fact.Action, 32, "audit")
	ts := fact.OccurredAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	var msg rfc5424.SyslogMessage
	msg.SetPriority(syslogPriority(fact.Outcome))
	msg.SetVersion(1)
	msg.SetTimestamp(ts.Format(time.RFC3339Nano))
	msg.SetHostname(host)
	msg.SetAppname("kanri")
	msg.SetProcID(strconv.Itoa(os.Getpid()))
	msg.SetMsgID(msgID)

	const sdID = "kanri@32473"
	msg.SetParameter(sdID, "id", fact.ID)
	msg.SetParameter(sdID, "action", fact.Action)
	msg.SetParameter(sdID, "outcome", fact.Outcome)
	if fact.CorrelationID != "" {
		msg.SetParameter(sdID, "corrId", fact.CorrelationID)
	}
	if fact.Actor != "" {
		msg.SetParameter(sdID, "actor", fact.Actor)
	}
	if fact.Object != "" {
		msg.SetParameter(sdID, "object", fact.Object)
	}
	if fact.ChainSeq > 0 {
		msg.SetParameter(sdID, "seq", strconv.FormatInt(fact.ChainSeq, 10))
	}
	if fact.EntryHash != "" {
		msg.SetParameter(sdID, "hash", fact.EntryHash)
	}
	if fact.PrevHash != "" {
		msg.SetParameter(sdID, "prevHash", fact.PrevHash)
	}
	msg.SetMessage(fmt.Sprintf("action=%s outcome=%s id=%s", fact.Action, fact.Outcome, fact.ID))

	if out, err := msg.String(); err == nil && out != "" {
		return out
	}
	return fmt.Sprintf("<%d>1 %s %s kanri %d %s - action=%s outcome=%s id=%s",
		syslogPriority(fact.Outcome), ts.Format(time.RFC3339), host, os.Getpid(), msgID, fact.Action, fact.Outcome, fact.ID)
}

// FormatCEF formats an immutable audit fact into ArcSight Common Event Format (CEF:0).
func FormatCEF(fact audit.Fact) string {
	ts := fact.OccurredAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	sig := escapeCEFHeader(fact.Action)
	name := escapeCEFHeader(fact.Action)
	ext := []string{
		"rt=" + strconv.FormatInt(ts.UnixMilli(), 10),
		"externalId=" + escapeCEFExt(fact.ID),
		"outcome=" + escapeCEFExt(fact.Outcome),
	}
	if fact.Actor != "" {
		ext = append(ext, "suser="+escapeCEFExt(fact.Actor))
	}
	if fact.Object != "" {
		ext = append(ext, "duser="+escapeCEFExt(fact.Object))
	}
	if fact.CorrelationID != "" {
		ext = append(ext, "cs2="+escapeCEFExt(fact.CorrelationID), "cs2Label=correlationId")
	}
	if fact.EntryHash != "" {
		ext = append(ext, "cs1="+escapeCEFExt(fact.EntryHash), "cs1Label=entryHash")
	}
	if fact.ChainSeq > 0 {
		ext = append(ext, "cn1="+strconv.FormatInt(fact.ChainSeq, 10), "cn1Label=chainSeq")
	}
	return fmt.Sprintf("CEF:0|Kanri|KnowledgePlatform|1.0|%s|%s|%d|%s",
		sig, name, cefSeverity(fact.Outcome), strings.Join(ext, " "))
}

func sanitizeSyslogToken(raw string, maxLen int, fallback string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= 33 && r <= 126 {
			b.WriteRune(r)
			if b.Len() >= maxLen {
				break
			}
		}
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

func escapeCEFHeader(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `|`, `\|`, "\r", "", "\n", "")
	return r.Replace(s)
}

func escapeCEFExt(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `=`, `\=`, "\r", "", "\n", `\n`)
	return r.Replace(s)
}
