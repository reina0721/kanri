package verification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
)

const statementCollection = store.ColDeliveryStatements

type receiptRoutes map[string]http.Handler

func (r receiptRoutes) AddRoute(v transport.Route) error { r[v.Path] = v.Handle; return nil }

type receiptResponder struct{}

func (receiptResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (receiptResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (receiptResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (receiptResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (receiptResponder) Decode(_ http.ResponseWriter, r *http.Request, dst any) bool {
	return json.NewDecoder(r.Body).Decode(dst) == nil
}

type receiptGuard struct{ principal access.Principal }

func (g receiptGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, &g.principal) }
}
func (g receiptGuard) RequireBearerOnly(_ string, n func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(n)
}
func (g receiptGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

type receiptMail func(context.Context, string, string, string) error

func (f receiptMail) SendVerification(ctx context.Context, to, subject, body string) error {
	return f(ctx, to, subject, body)
}

type stagedMail struct {
	old    receiptMail
	result func(context.Context, string, string, string) (string, error)
}

func (m stagedMail) SendVerification(ctx context.Context, to, subject, body string) error {
	return m.old(ctx, to, subject, body)
}
func (m stagedMail) SendVerificationResult(ctx context.Context, to, subject, body string) (string, error) {
	return m.result(ctx, to, subject, body)
}

type receiptFixture struct {
	st      *memds.Store
	router  *memds.Router
	routes  receiptRoutes
	millis  atomic.Int64
	runtime *Runtime
}

func newReceiptFixture(t *testing.T, reliable bool, mailer api.Mailer) *receiptFixture {
	t.Helper()
	st := memds.NewStore("receipt")
	// Only ensure non-statement schemas initially so !reliable can verify statement collection isn't created.
	for _, spec := range store.Schemas() {
		if spec.Collection == statementCollection {
			continue
		}
		if err := st.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	router := memds.NewRouter(st)
	f := &receiptFixture{st: st, router: router, routes: receiptRoutes{}}
	account := &verificationtest.Account{UUID: "bound-owner", Token: "verified-session", Email: "bound@example.test", Method: "email"}
	factors, err := BindFactorStorage(FactorStorageInputs{Router: router, Factors: account})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := BindRuntimeClock(RuntimeInputs{Repository: factors})
	if err != nil {
		t.Fatal(err)
	}
	f.millis.Store(time.Date(2026, 6, 17, 12, 0, 0, 0, time.UTC).UnixMilli())
	f.runtime = runtime
	runtime.use.Now = func() time.Time { return time.UnixMilli(f.millis.Load()).UTC() }
	units := new(unitSink)
	templates, err := RegisterTemplates(units)
	if err != nil {
		t.Fatal(err)
	}
	if err := units.unit.Init(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	var sender *Sender
	if reliable {
		delivery, err := BindDeliveryStore(MailStorageInputs{Router: router})
		if err != nil {
			t.Fatal(err)
		}
		sender, err = BindMailSender(MailInputs{Units: units, Runtime: runtime, Templates: templates, Mailer: legacyDelivery(mailer, true), Storage: delivery})
		if err != nil {
			t.Fatal(err)
		}
	} else {
		sender, err = BindMail(units, runtime, templates, mailer, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := units.unit.Init(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	var next atomic.Uint64
	gen := entropy.GenerateFunc(func(string, int) (string, error) { return fmt.Sprintf("%06d", next.Add(1)), nil })
	if err := BindHTTPSources(HTTPInputs{
		Routes:    f.routes,
		Runtime:   runtime,
		Sender:    sender,
		Guard:     receiptGuard{principal: access.Principal{AccountID: account.UUID}},
		Responder: receiptResponder{},
		Random:    gen,
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *receiptFixture) post(ctx context.Context, bound bool, body string) *httptest.ResponseRecorder {
	path := "/api/v1/verification/email-codes"
	if bound {
		path = "/api/v1/me/2fa/email-codes"
	}
	req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(body))
	w := httptest.NewRecorder()
	f.routes[path].ServeHTTP(w, req)
	return w
}

const verificationBody = `{"email":"wire@example.test","purpose":"login"}`
const boundVerificationBody = `{"purpose":"general"}`

func requireMailWire(t *testing.T, w *httptest.ResponseRecorder, _, success, cooling bool, _ string) {
	t.Helper()
	if success {
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"sent":true`) {
			t.Errorf("expected 200 sent, got status=%d body=%s", w.Code, w.Body)
		}
		return
	}
	if cooling {
		if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), `"verification.cooldown_active"`) {
			t.Errorf("expected 429 cooldown, got status=%d body=%s", w.Code, w.Body)
		}
		return
	}
	if w.Code < 400 {
		t.Errorf("expected failure status, got %d body=%s", w.Code, w.Body)
	}
}

func requireReceiptCount(t *testing.T, st *memds.Store, coll string, filter datastore.Filter, want int64) {
	t.Helper()
	n, err := st.Collection(coll).Count(t.Context(), filter)
	if err != nil || n != want {
		t.Errorf("collection %s count=%d want=%d err=%v", coll, n, want, err)
	}
}

func TestDeliveryStatementsPreserveBothMailRoutes(t *testing.T) {
	for _, reliable := range []bool{false, true} {
		t.Run(fmt.Sprintf("reliable=%t", reliable), func(t *testing.T) {
			var f *receiptFixture
			var outcome, kind, coll, recipient string
			var result error
			var oldCalls, newCalls int
			check := func(_ context.Context, to, subject, body string) error {
				t.Helper()
				if to != recipient || !strings.HasPrefix(subject, "Kanri") {
					t.Error("unexpected recipient or subject")
				}
				var reserved struct {
					Code string `json:"verificationCode"`
				}
				found, err := f.st.Collection(coll).FindOne(t.Context(), datastore.Eq("used", false), &reserved)
				if err != nil || !found || len(reserved.Code) != 6 || !strings.Contains(body, ">"+reserved.Code+"<") {
					t.Error("delivery did not see its committed challenge and rendered code", err)
				}
				if reliable {
					requireReceiptCount(t, f.st, statementCollection, datastore.And(
						datastore.Eq("kind", kind),
						datastore.Eq("outcome", "reserved"),
						datastore.Eq("restoration", "pending"),
					), 1)
				}
				return result
			}
			mailer := stagedMail{old: func(c context.Context, to, sub, body string) error { oldCalls++; return check(c, to, sub, body) }, result: func(c context.Context, to, sub, body string) (string, error) {
				newCalls++
				return outcome, check(c, to, sub, body)
			}}
			f = newReceiptFixture(t, reliable, mailer)
			for _, bound := range []bool{false, true} {
				kind, coll, recipient = "general", store.ColGeneralEmail, "wire@example.test"
				body := verificationBody
				if bound {
					kind, coll, recipient = "factor", store.ColFactorEmail, "bound@example.test"
					body = boundVerificationBody
				}
				for _, state := range []string{"pre_send", "rejected", "unknown", "accepted"} {
					outcome, result = state, errors.New("local synthetic failure")
					if state == "accepted" {
						result = nil
					}
					success := result == nil
					want := "失败，邮件发送失败"
					restoration := "restored"
					if success {
						want = "成功"
						restoration = "none"
					}
					before := oldCalls + newCalls
					requireMailWire(t, f.post(t.Context(), bound, body), bound, success, false, want)
					if oldCalls+newCalls != before+1 || reliable && oldCalls != 0 || !reliable && newCalls != 0 {
						t.Fatal("wrong SMTP method or count")
					}
					if reliable {
						requireReceiptCount(t, f.st, statementCollection, datastore.And(
							datastore.Eq("kind", kind),
							datastore.Eq("outcome", state),
							datastore.Eq("restoration", restoration),
							datastore.Eq("open", state == "unknown"),
						), 1)
					}
					var challenges int64
					if success {
						challenges = 1
					}
					requireReceiptCount(t, f.st, coll, datastore.And(datastore.Eq("used", false), datastore.Eq("totalCreateTimesToday", 1)), challenges)
				}
				before := oldCalls + newCalls
				requireMailWire(t, f.post(t.Context(), bound, body), bound, false, true, "")
				requireMailWire(t, f.post(t.Context(), bound, `{"email":"wire@example.test","purpose":"invalid-purpose"}`), bound, false, false, "")
				if before != oldCalls+newCalls {
					t.Fatal("cooldown or missing template sent mail")
				}
				if reliable {
					requireReceiptCount(t, f.st, statementCollection, datastore.Eq("kind", kind), 4)
				}
			}
			if !reliable && f.st.HasCollection(statementCollection) {
				t.Fatal("old binding created a delivery store")
			}
		})
	}
}

func TestDeliveryStatementOldSenderCannotUndoNewGeneration(t *testing.T) {
	firstStarted, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	var f *receiptFixture
	mailer := receiptMail(func(ctx context.Context, _, _, body string) error {
		switch calls.Add(1) {
		case 1:
			close(firstStarted)
			select {
			case <-release:
			case <-t.Context().Done():
				return t.Context().Err()
			}
			return context.Canceled
		case 2:
			if !strings.Contains(body, ">000002<") {
				t.Error("second generation rendered a different code")
			}
			return nil
		default:
			return errors.New("duplicate call")
		}
	})
	f = newReceiptFixture(t, true, mailer)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reply := make(chan *httptest.ResponseRecorder, 1)
	go func() { reply <- f.post(ctx, false, verificationBody) }()
	select {
	case <-firstStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first send did not reach SMTP")
	}
	requireReceiptCount(t, f.st, statementCollection, datastore.Eq("outcome", "reserved"), 1)
	cancel()
	f.millis.Add(time.Minute.Milliseconds())
	requireMailWire(t, f.post(t.Context(), false, verificationBody), false, true, false, "成功")
	close(release)
	released = true
	select {
	case w := <-reply:
		requireMailWire(t, w, false, false, false, "失败，邮件发送失败")
	case <-time.After(8 * time.Second):
		t.Fatal("canceled sender did not complete")
	}
	requireReceiptCount(t, f.st, statementCollection, datastore.And(datastore.Eq("outcome", "accepted"), datastore.Eq("restoration", "none")), 1)
	requireReceiptCount(t, f.st, statementCollection, datastore.And(datastore.Eq("outcome", "unknown"), datastore.Eq("restoration", "superseded")), 1)
	requireReceiptCount(t, f.st, store.ColGeneralEmail, datastore.And(datastore.Eq("verificationCode", "000002"), datastore.Eq("used", false), datastore.Eq("totalCreateTimesToday", 2)), 1)
	if calls.Load() != 2 {
		t.Fatal("superseded request triggered another delivery")
	}
}

func TestStatementWriteFailurePreservesLiveReturnAndCompensation(t *testing.T) {
	var accepted bool
	calls := 0
	mailer := receiptMail(func(context.Context, string, string, string) error {
		calls++
		if !accepted {
			return errors.New("unclassified rejection")
		}
		return nil
	})
	f := newReceiptFixture(t, true, mailer)
	f.st.SetValidator(statementCollection, func(doc map[string]any) error {
		if doc["outcome"] != "reserved" {
			return errors.New("statement update forbidden")
		}
		return nil
	})
	requireMailWire(t, f.post(t.Context(), false, verificationBody), false, false, false, "失败，邮件发送失败")
	requireReceiptCount(t, f.st, store.ColGeneralEmail, datastore.All(), 0)
	accepted = true
	requireMailWire(t, f.post(t.Context(), false, verificationBody), false, true, false, "成功")
	requireReceiptCount(t, f.st, store.ColGeneralEmail, datastore.And(datastore.Eq("used", false), datastore.Eq("totalCreateTimesToday", 1)), 1)
	requireReceiptCount(t, f.st, statementCollection, datastore.And(datastore.Eq("outcome", "reserved"), datastore.Eq("restoration", "pending"), datastore.Eq("open", true)), 2)
	if calls != 2 {
		t.Fatal("failed journal writes repeated delivery")
	}
}

func TestDeliveryAndRestorationFailureRetainDistinctWireMessage(t *testing.T) {
	var f *receiptFixture
	calls := 0
	mailer := stagedMail{
		old: func(context.Context, string, string, string) error { t.Fatal("called both SMTP ports"); return nil },
		result: func(context.Context, string, string, string) (string, error) {
			calls++
			if calls == 1 {
				return "accepted", nil
			}
			f.st.SetValidator(store.ColGeneralEmail, func(doc map[string]any) error {
				if doc["verificationCode"] == "000001" {
					return errors.New("restore write rejected")
				}
				return nil
			})
			return "rejected", errors.New("synthetic relay refusal")
		},
	}
	f = newReceiptFixture(t, true, mailer)
	requireMailWire(t, f.post(t.Context(), false, verificationBody), false, true, false, "成功")
	f.millis.Add(time.Minute.Milliseconds())
	requireMailWire(t, f.post(t.Context(), false, verificationBody), false, false, false, "失败，邮件发送和状态恢复失败")
	requireReceiptCount(t, f.st, statementCollection, datastore.And(datastore.Eq("outcome", "rejected"), datastore.Eq("restoration", "failed"), datastore.Eq("open", true)), 1)
	requireReceiptCount(t, f.st, store.ColGeneralEmail, datastore.And(datastore.Eq("verificationCode", "000002"), datastore.Eq("totalCreateTimesToday", 2)), 1)
	if calls != 2 {
		t.Fatal("restore failure triggered another delivery")
	}
}

func TestDeliveryStatementReservationFailureDoesNotSend(t *testing.T) {
	calls := 0
	f := newReceiptFixture(t, true, receiptMail(func(context.Context, string, string, string) error { calls++; return nil }))
	f.st.SetValidator(statementCollection, func(doc map[string]any) error {
		if doc["outcome"] != "accepted" {
			return errors.New("statement reserve rejected")
		}
		return nil
	})
	for _, bound := range []bool{false, true} {
		body := verificationBody
		if bound {
			body = boundVerificationBody
		}
		requireMailWire(t, f.post(t.Context(), bound, body), bound, false, false, "")
	}
	for _, coll := range []string{store.ColGeneralEmail, store.ColFactorEmail, statementCollection} {
		requireReceiptCount(t, f.st, coll, datastore.All(), 0)
	}
	if calls != 0 {
		t.Fatal("mail escaped an aborted reservation")
	}
}

func TestReliableMailRejectsUncommittedCallerTransaction(t *testing.T) {
	calls := 0
	f := newReceiptFixture(t, true, receiptMail(func(context.Context, string, string, string) error { calls++; return nil }))
	for _, bound := range []bool{false, true} {
		body := verificationBody
		if bound {
			body = boundVerificationBody
		}
		err := f.st.WithinTx(t.Context(), func(tx context.Context) error {
			requireMailWire(t, f.post(tx, bound, body), bound, false, false, "")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, coll := range []string{store.ColGeneralEmail, store.ColFactorEmail, statementCollection} {
		requireReceiptCount(t, f.st, coll, datastore.All(), 0)
	}
	if calls != 0 {
		t.Fatal("mail escaped the calling transaction")
	}
}

func TestUnrecognizedSenderStageBecomesUnknown(t *testing.T) {
	calls := 0
	mailer := stagedMail{old: func(context.Context, string, string, string) error {
		t.Fatal("fallback doubled the delivery")
		return nil
	}, result: func(context.Context, string, string, string) (string, error) {
		calls++
		return "untrusted-result-value", errors.New("untrusted response")
	}}
	f := newReceiptFixture(t, true, mailer)
	requireMailWire(t, f.post(t.Context(), false, verificationBody), false, false, false, "失败，邮件发送失败")
	requireReceiptCount(t, f.st, statementCollection, datastore.And(datastore.Eq("outcome", "unknown"), datastore.Eq("restoration", "restored"), datastore.Eq("open", true)), 1)
	if calls != 1 {
		t.Fatal("unexpected delivery count")
	}
}

func TestTwoLiveMailFailuresRestoreSecondReservationsBeforeImage(t *testing.T) {
	for _, reliable := range []bool{false, true} {
		t.Run(fmt.Sprintf("reliable=%t", reliable), func(t *testing.T) {
			var calls atomic.Int32
			entered := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
			release := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
			results := [2]chan *httptest.ResponseRecorder{make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)}
			mailer := receiptMail(func(ctx context.Context, _, _, _ string) error {
				i := int(calls.Add(1)) - 1
				close(entered[i])
				select {
				case <-release[i]:
				case <-ctx.Done():
				}
				return errors.New("unsuccessful delivery")
			})
			f := newReceiptFixture(t, reliable, mailer)
			at := f.millis.Load()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			for i := range 2 {
				go func() {
					results[i] <- f.post(ctx, false, strings.ReplaceAll(verificationBody, "wire@example.test", "bound@example.test"))
				}()
				select {
				case <-entered[i]:
				case <-time.After(5 * time.Second):
					t.Fatal("send did not start")
				}
				f.millis.Add(time.Minute.Milliseconds())
			}
			for i := range 2 {
				close(release[i])
				select {
				case w := <-results[i]:
					requireMailWire(t, w, false, false, false, "失败，邮件发送失败")
				case <-time.After(5 * time.Second):
					t.Fatal("no synchronous failure")
				}
			}
			requireReceiptCount(t, f.st, store.ColGeneralEmail, datastore.And(
				datastore.Eq("verificationCode", "000001"),
				datastore.Eq("verificationCreatedDate", at),
				datastore.Eq("used", false),
				datastore.Eq("totalCreateTimesToday", 1),
				datastore.Eq("totalVerifierTimesToday", 0),
			), 1)
			if reliable {
				for _, r := range []string{"superseded", "restored"} {
					requireReceiptCount(t, f.st, statementCollection, datastore.And(datastore.Eq("outcome", "unknown"), datastore.Eq("restoration", r)), 1)
				}
			}
			if calls.Load() != 2 || f.runtime.use.VerifyEmail(t.Context(), "bound@example.test", "000001", "login") != nil || f.runtime.use.VerifyEmail(t.Context(), "bound@example.test", "000001", "login") == nil {
				t.Fatal("original generation did not retain its validity and one-use semantics")
			}
		})
	}
}
