package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakeRuntimeCfg struct {
	mu   sync.Mutex
	docs map[string][]byte
}

func newFakeRuntimeCfg() *fakeRuntimeCfg {
	return &fakeRuntimeCfg{docs: map[string][]byte{}}
}

func (f *fakeRuntimeCfg) Set(ns string, v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(v)
	f.docs[ns] = raw
}

func (f *fakeRuntimeCfg) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.docs[namespace]
	return raw, 1, ok, nil
}

type fakeMail struct {
	mu   sync.Mutex
	sent []MailMessage
	err  error
}

func (m *fakeMail) Deliver(_ context.Context, msg MailMessage) (MailDeliveryResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return MailDeliveryResult{}, m.err
	}
	m.sent = append(m.sent, msg)
	return MailDeliveryResult{Stage: "sent"}, nil
}

type fakeAccounts struct {
	items map[string]AccountSummary
	err   error
}

func (a *fakeAccounts) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	if a.err != nil {
		return AccountSummary{}, false, a.err
	}
	acc, ok := a.items[id]
	return acc, ok, nil
}

type fakeUserPrefs struct {
	items map[string]UserPreferences
}

func (u *fakeUserPrefs) PreferencesByAccountID(_ context.Context, id string) (UserPreferences, bool, error) {
	p, ok := u.items[id]
	return p, ok, nil
}

type publishedEvent struct {
	Target  string
	Type    string
	Payload []byte
}

type fakeRealtime struct {
	mu     sync.Mutex
	events []publishedEvent
}

func (r *fakeRealtime) PublishRoom(_ context.Context, roomKey, event string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, publishedEvent{Target: "room:" + roomKey, Type: event, Payload: payload})
	return nil
}

func (r *fakeRealtime) PublishUser(_ context.Context, accountID, event string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, publishedEvent{Target: "user:" + accountID, Type: event, Payload: payload})
	return nil
}

type fakeEnqueuer struct {
	mu   sync.Mutex
	reqs []jobs.Request
}

func (e *fakeEnqueuer) Enqueue(_ context.Context, req jobs.Request) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reqs = append(e.reqs, req)
	return "job_" + req.DedupeKey, nil
}

func (e *fakeEnqueuer) CancelByDedupe(context.Context, string) error { return nil }
func (e *fakeEnqueuer) GetStatus(context.Context, string) (jobs.Record, bool, error) {
	return jobs.Record{}, false, nil
}

type fakePushAndIM struct {
	mu      sync.Mutex
	sendFn  func(msg push.Message) (push.DeliveryResult, error)
	imFn    func(target push.IMTarget, msg push.IMMessage) (push.DeliveryResult, error)
	sent    []push.Message
	imSent  []struct {
		target push.IMTarget
		msg    push.IMMessage
	}
}

func (p *fakePushAndIM) Send(_ context.Context, msg push.Message) (push.DeliveryResult, error) {
	p.mu.Lock()
	p.sent = append(p.sent, msg)
	fn := p.sendFn
	p.mu.Unlock()
	if fn != nil {
		return fn(msg)
	}
	return push.DeliveryResult{Delivered: true, StatusCode: 201, ChannelUsed: msg.Subscription.Channel, LatencyMs: 12}, nil
}

func (p *fakePushAndIM) SendIM(_ context.Context, target push.IMTarget, msg push.IMMessage) (push.DeliveryResult, error) {
	p.mu.Lock()
	p.imSent = append(p.imSent, struct {
		target push.IMTarget
		msg    push.IMMessage
	}{target: target, msg: msg})
	fn := p.imFn
	p.mu.Unlock()
	if fn != nil {
		return fn(target, msg)
	}
	return push.DeliveryResult{Delivered: true, StatusCode: 200, ChannelUsed: "im:" + target.Provider, LatencyMs: 15}, nil
}

type failingHandle struct {
	err error
}

func (h failingHandle) OwnerID() string                   { return OwnerID }
func (h failingHandle) StoreID() string                   { return "broken" }
func (h failingHandle) Store() (datastore.Store, error)   { return nil, h.err }
func (h failingHandle) OnSwitch(func()) func()            { return func() {} }

func TestRegisterPushDeviceDedupeAndChannels(t *testing.T) {
	ctx := t.Context()
	clk := &fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)}
	router := memstore.NewRouter(memstore.New("notif-test"), nil)
	st := New(Deps{Handle: router.For(OwnerID), Clock: clk})

	// Accept all 4 channels.
	for _, ch := range []string{push.ChannelWebPush, push.ChannelMobile, push.ChannelFCM, push.ChannelAPNs} {
		dev, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{
			AccountID: "u1",
			Channel:   ch,
			Endpoint:  "https://push.example/" + ch,
			Label:     "dev-" + ch,
		})
		if err != nil {
			t.Fatalf("register %s: %v", ch, err)
		}
		if dev.Channel != ch {
			t.Fatalf("channel = %q, want %q", dev.Channel, ch)
		}
	}

	// Reject unsupported channel.
	if _, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{
		AccountID: "u1",
		Channel:   "carrier_pigeon",
		Endpoint:  "pigeon-1",
	}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unsupported channel, got %v", err)
	}

	// Deduplicate by (accountId, endpoint): re-register updates in place without creating duplicate.
	clk.Advance(2 * time.Hour)
	firstList, err := st.ListPushDevices(ctx, "u1")
	if err != nil || len(firstList) != 4 {
		t.Fatalf("expected 4 devices, got %d, err=%v", len(firstList), err)
	}
	var origWeb api.PushDevice
	for _, d := range firstList {
		if d.Channel == push.ChannelWebPush {
			origWeb = d
		}
	}
	updated, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{
		AccountID:  "u1",
		Channel:    push.ChannelWebPush,
		Platform:   "desktop",
		Label:      "Updated Browser",
		Endpoint:   origWeb.Endpoint,
		P256DH:     "new-p256dh",
		AuthSecret: "new-auth",
	})
	if err != nil {
		t.Fatalf("re-register webpush: %v", err)
	}
	if updated.DeviceID != origWeb.DeviceID {
		t.Fatalf("expected same DeviceID %q, got %q", origWeb.DeviceID, updated.DeviceID)
	}
	if updated.CreatedAt != origWeb.CreatedAt {
		t.Fatalf("expected CreatedAt preserved")
	}
	if updated.LastUsedAt <= origWeb.LastUsedAt || updated.Label != "Updated Browser" || updated.P256DH != "new-p256dh" {
		t.Fatalf("expected metadata updated, got %+v", updated)
	}
	afterList, err := st.ListPushDevices(ctx, "u1")
	if err != nil || len(afterList) != 4 {
		t.Fatalf("expected deduped count 4, got %d, err=%v", len(afterList), err)
	}
}

func TestDeliverPushJobCheckpointRetryPruneAndDatastoreError(t *testing.T) {
	ctx := t.Context()
	clk := &fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)}
	router := memstore.NewRouter(memstore.New("notif-push-retry"), nil)
	rcfg := newFakeRuntimeCfg()
	rcfg.Set("site.branding", map[string]any{
		"siteName":      "Kanri",
		"publicBaseUrl": "https://docs.kanri.example",
	})

	var attemptNum int
	pushMock := &fakePushAndIM{}
	pushMock.sendFn = func(msg push.Message) (push.DeliveryResult, error) {
		switch msg.Subscription.Endpoint {
		case "https://ep/ok":
			return push.DeliveryResult{Delivered: true, StatusCode: 201, ChannelUsed: push.ChannelWebPush}, nil
		case "https://ep/flaky":
			if attemptNum == 1 {
				return push.DeliveryResult{StatusCode: 503, ChannelUsed: push.ChannelWebPush}, push.ErrRetryable
			}
			return push.DeliveryResult{Delivered: true, StatusCode: 201, ChannelUsed: push.ChannelWebPush}, nil
		case "https://ep/expired":
			return push.DeliveryResult{Expired: true, StatusCode: 410, ChannelUsed: push.ChannelWebPush}, nil
		default:
			return push.DeliveryResult{}, errors.New("unexpected endpoint")
		}
	}

	st := New(Deps{
		Handle:     router.For(OwnerID),
		Push:       pushMock,
		RuntimeCfg: rcfg,
		Clock:      clk,
	})

	devOK, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{AccountID: "u1", Channel: push.ChannelWebPush, Endpoint: "https://ep/ok"})
	if err != nil {
		t.Fatal(err)
	}
	devFlaky, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{AccountID: "u1", Channel: push.ChannelWebPush, Endpoint: "https://ep/flaky"})
	if err != nil {
		t.Fatal(err)
	}
	devExp, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{AccountID: "u1", Channel: push.ChannelWebPush, Endpoint: "https://ep/expired"})
	if err != nil {
		t.Fatal(err)
	}

	clk.Advance(time.Hour)
	payload, _ := json.Marshal(deliveryJobPayload{
		RecipientAccountID: "u1",
		NotificationID:     "ntf_1",
		Kind:               "comment.mention",
		Title:              "Mentioned",
		Body:               "Check this out",
		SpaceID:            "sp-1",
		NodeID:             "n-9",
		ResourceID:         "cmt-3",
	})

	// Attempt 1: devOK succeeds, devExp is pruned, devFlaky fails with ErrRetryable -> checkpoint saved, error returned!
	attemptNum = 1
	var savedCheckpoint json.RawMessage
	err = st.DeliverPushJob(ctx, jobs.JobContext{
		Payload: payload,
		SaveCheckpoint: func(_ context.Context, value any) error {
			raw, mErr := json.Marshal(value)
			savedCheckpoint = raw
			return mErr
		},
	})
	if !errors.Is(err, push.ErrRetryable) {
		t.Fatalf("attempt 1 expected ErrRetryable, got %v", err)
	}
	if len(savedCheckpoint) == 0 {
		t.Fatalf("expected checkpoint to be saved on partial failure")
	}

	// Verify deep link URL was passed in push.Message.URL!
	for _, m := range pushMock.sent {
		if m.URL != "https://docs.kanri.example/s/sp-1/node/n-9?commentId=cmt-3" {
			t.Fatalf("push Message.URL = %q, want deep link", m.URL)
		}
	}

	// Verify expired device pruned and devOK lastUsedAt updated.
	devs, err := st.ListPushDevices(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("expected expired device %s pruned (2 remaining), got %d", devExp.DeviceID, len(devs))
	}
	for _, d := range devs {
		if d.DeviceID == devOK.DeviceID && d.LastUsedAt != clk.Now().UnixMilli() {
			t.Fatalf("expected devOK lastUsedAt updated to %d, got %d", clk.Now().UnixMilli(), d.LastUsedAt)
		}
		if d.DeviceID == devFlaky.DeviceID && d.LastUsedAt == clk.Now().UnixMilli() {
			t.Fatalf("failed device should not have lastUsedAt updated")
		}
	}

	// Attempt 2 with saved checkpoint: devOK must NOT be re-sent; devFlaky succeeds!
	pushMock.sent = nil
	attemptNum = 2
	clk.Advance(time.Minute)
	err = st.DeliverPushJob(ctx, jobs.JobContext{
		Payload:    payload,
		Checkpoint: savedCheckpoint,
	})
	if err != nil {
		t.Fatalf("attempt 2 expected nil, got %v", err)
	}
	if len(pushMock.sent) != 1 || pushMock.sent[0].Subscription.Endpoint != "https://ep/flaky" {
		t.Fatalf("attempt 2 should only send to devFlaky (deduping devOK), sent=%+v", pushMock.sent)
	}

	// Datastore error MUST be propagated, not swallowed!
	brokenStore := New(Deps{
		Handle: failingHandle{err: errors.New("db down")},
		Push:   pushMock,
	})
	if err := brokenStore.DeliverPushJob(ctx, jobs.JobContext{Payload: payload}); err == nil {
		t.Fatalf("expected datastore error to be propagated from DeliverPushJob, got nil")
	}
}

func TestDeliverEmailJobTransientErrorAndLocalizedTemplate(t *testing.T) {
	ctx := t.Context()
	rcfg := newFakeRuntimeCfg()
	rcfg.Set("site.branding", map[string]any{
		"siteName":      "Kanri HQ",
		"publicBaseUrl": "https://wiki.kanri.example",
		"supportEmail":  "help@kanri.example",
		"defaultLocale": "en",
	})
	mailMock := &fakeMail{}
	accMock := &fakeAccounts{
		items: map[string]AccountSummary{
			"u-ja": {AccountID: "u-ja", Email: "taro@kanri.example"},
		},
	}
	prefsMock := &fakeUserPrefs{
		items: map[string]UserPreferences{
			"u-ja": {Locale: "ja", Timezone: "Asia/Tokyo"},
		},
	}
	st := New(Deps{
		Mail:       mailMock,
		Accounts:   accMock,
		UserPrefs:  prefsMock,
		RuntimeCfg: rcfg,
	})

	payload, _ := json.Marshal(deliveryJobPayload{
		RecipientAccountID: "u-ja",
		NotificationID:     "ntf_ja",
		Kind:               "approval.submitted",
		Title:              "Q3 Plan",
		Body:               "Please approve",
		SpaceID:            "sp-1",
		NodeID:             "n-5",
		ResourceID:         "apr-99",
		CreatedAt:          time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC).UnixMilli(),
	})

	// Transient account lookup error must be returned!
	accMock.err = errors.New("temporary directory outage")
	if err := st.DeliverEmailJob(ctx, payload); err == nil {
		t.Fatalf("expected transient account lookup error to be returned")
	}
	accMock.err = nil

	// Now succeed and verify Japanese localized template + deep link CTA.
	if err := st.DeliverEmailJob(ctx, payload); err != nil {
		t.Fatalf("DeliverEmailJob: %v", err)
	}
	if len(mailMock.sent) != 1 {
		t.Fatalf("expected 1 email, got %d", len(mailMock.sent))
	}
	msg := mailMock.sent[0]
	if !strings.Contains(msg.Subject, "承認リクエスト") {
		t.Fatalf("expected Japanese localized subject, got %q", msg.Subject)
	}
	if !strings.Contains(msg.HTML, "https://wiki.kanri.example/s/sp-1/node/n-5?approvalId=apr-99") {
		t.Fatalf("expected deep link in HTML email: %s", msg.HTML)
	}
	if !strings.Contains(msg.HTML, "JST") {
		t.Fatalf("expected Asia/Tokyo formatted timestamp in HTML email: %s", msg.HTML)
	}
}

func TestMarkReadAndMarkAllReadPublishRealtimeEvents(t *testing.T) {
	ctx := t.Context()
	clk := &fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)}
	router := memstore.NewRouter(memstore.New("notif-rt"), nil)
	rt := &fakeRealtime{}
	st := New(Deps{Handle: router.For(OwnerID), Realtime: rt, Clock: clk})

	for i := range 3 {
		if err := st.Dispatch(ctx, api.NotifyInput{
			RecipientAccountID: "u1",
			Kind:               "comment.mention",
			Title:              "Item",
			Body:               "Body",
			ResourceID:         "r" + string(rune('1'+i)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	items, total, unread, err := st.ListNotifications(ctx, "u1", false, 1, 10)
	if err != nil || total != 3 || unread != 3 {
		t.Fatalf("list = total=%d unread=%d err=%v", total, unread, err)
	}

	rt.events = nil
	if err := st.MarkRead(ctx, "u1", items[0].NotificationID); err != nil {
		t.Fatal(err)
	}
	if len(rt.events) != 1 || rt.events[0].Type != "notification.read" {
		t.Fatalf("expected notification.read realtime event on MarkRead, got %+v", rt.events)
	}

	rt.events = nil
	marked, err := st.MarkAllRead(ctx, "u1")
	if err != nil || marked != 2 {
		t.Fatalf("MarkAllRead = %d, err=%v", marked, err)
	}
	if len(rt.events) != 1 || rt.events[0].Type != "notification.read" {
		t.Fatalf("expected notification.read realtime event on MarkAllRead, got %+v", rt.events)
	}
}

func TestCleanupSweepRetentionAndMaxPerUser(t *testing.T) {
	ctx := t.Context()
	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: base}
	router := memstore.NewRouter(memstore.New("notif-cleanup"), nil)
	rcfg := newFakeRuntimeCfg()
	rcfg.Set("notifications", map[string]any{
		"inAppEnabled":  true,
		"retentionDays": 30,
		"maxPerUser":    20,
	})
	st := New(Deps{Handle: router.For(OwnerID), RuntimeCfg: rcfg, Clock: clk})

	// Insert 3 old expired notifications (45 days ago).
	clk.Set(base.Add(-45 * 24 * time.Hour))
	for range 3 {
		if err := st.Dispatch(ctx, api.NotifyInput{RecipientAccountID: "u1", Kind: "comment.mention", Title: "Old"}); err != nil {
			t.Fatal(err)
		}
	}

	// Insert 25 recent notifications for u1 (exceeds maxPerUser=20 by 5).
	clk.Set(base.Add(-time.Hour))
	for i := range 25 {
		clk.Advance(time.Second)
		if err := st.Dispatch(ctx, api.NotifyInput{
			RecipientAccountID: "u1",
			Kind:               "comment.reply",
			Title:              "Recent",
			ResourceID:         string(rune('a' + i)),
		}); err != nil {
			t.Fatal(err)
		}
	}

	clk.Set(base)
	rep, err := st.RunCleanupSweep(ctx)
	if err != nil {
		t.Fatalf("RunCleanupSweep: %v", err)
	}
	if rep.ExpiredDeleted != 3 {
		t.Fatalf("ExpiredDeleted = %d, want 3", rep.ExpiredDeleted)
	}
	if rep.OverflowDeleted != 5 {
		t.Fatalf("OverflowDeleted = %d, want 5", rep.OverflowDeleted)
	}
	_, total, _, err := st.ListNotifications(ctx, "u1", false, 1, 50)
	if err != nil || total != 20 {
		t.Fatalf("remaining notifications = %d, want 20 (err=%v)", total, err)
	}
}

func TestQuietHoursDNDAndDigestSweep(t *testing.T) {
	ctx := t.Context()
	// 14:30 UTC == 23:30 Asia/Tokyo (inside 22:00..08:00 overnight quiet hours!)
	clk := &fakeClock{now: time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)}
	router := memstore.NewRouter(memstore.New("notif-digest"), nil)
	rcfg := newFakeRuntimeCfg()
	rcfg.Set("site.branding", map[string]any{
		"siteName":      "Kanri",
		"publicBaseUrl": "https://docs.kanri.example",
	})
	mailMock := &fakeMail{}
	pushMock := &fakePushAndIM{}
	accMock := &fakeAccounts{
		items: map[string]AccountSummary{
			"u-quiet": {AccountID: "u-quiet", Email: "quiet@kanri.example"},
			"u-daily": {AccountID: "u-daily", Email: "daily@kanri.example"},
		},
	}
	prefsMock := &fakeUserPrefs{
		items: map[string]UserPreferences{
			"u-quiet": {Locale: "zh-Hans", Timezone: "Asia/Tokyo"},
			"u-daily": {Locale: "en", Timezone: "UTC"},
		},
	}
	st := New(Deps{
		Handle:     router.For(OwnerID),
		Mail:       mailMock,
		Push:       pushMock,
		Accounts:   accMock,
		UserPrefs:  prefsMock,
		RuntimeCfg: rcfg,
		Clock:      clk,
	})

	// Register push device for u-quiet to verify push is muted during DND.
	if _, err := st.RegisterPushDevice(ctx, api.RegisterDeviceInput{AccountID: "u-quiet", Channel: push.ChannelWebPush, Endpoint: "https://ep/q"}); err != nil {
		t.Fatal(err)
	}

	// Enable quiet hours 22:00..08:00 Asia/Tokyo (immediate mode when not quiet).
	if _, err := st.UpdatePreferences(ctx, api.Preferences{
		AccountID:          "u-quiet",
		InAppEnabled:       true,
		EmailEnabled:       true,
		PushEnabled:        true,
		QuietHoursEnabled:  true,
		QuietHoursStart:    "22:00",
		QuietHoursEnd:      "08:00",
		QuietHoursTimezone: "Asia/Tokyo",
		DigestMode:         api.DigestModeImmediate,
		DigestHour:         9,
	}); err != nil {
		t.Fatal(err)
	}

	// Configure u-daily for daily digest at 09:00 UTC.
	if _, err := st.UpdatePreferences(ctx, api.Preferences{
		AccountID:    "u-daily",
		InAppEnabled: true,
		EmailEnabled: true,
		PushEnabled:  false,
		DigestMode:   api.DigestModeDaily,
		DigestHour:   9,
	}); err != nil {
		t.Fatal(err)
	}

	// Dispatch two notifications to u-quiet during quiet hours, and one to u-daily.
	if err := st.Dispatch(ctx, api.NotifyInput{RecipientAccountID: "u-quiet", Kind: "comment.mention", Title: "Doc A", Body: "Hello 1", SpaceID: "sp-1", NodeID: "n-1", ResourceID: "c-1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Dispatch(ctx, api.NotifyInput{RecipientAccountID: "u-quiet", Kind: "approval.submitted", Title: "Doc B", Body: "Hello 2", SpaceID: "sp-1", NodeID: "n-2", ResourceID: "a-2"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Dispatch(ctx, api.NotifyInput{RecipientAccountID: "u-daily", Kind: "document.review_due", Title: "Runbook", Body: "Due soon", SpaceID: "sp-1", NodeID: "n-3"}); err != nil {
		t.Fatal(err)
	}

	// Neither immediate email nor push should have fired during quiet hours / daily mode!
	if len(mailMock.sent) != 0 {
		t.Fatalf("expected 0 immediate emails during quiet/digest mode, got %d", len(mailMock.sent))
	}
	if len(pushMock.sent) != 0 {
		t.Fatalf("expected 0 push notifications during quiet hours, got %d", len(pushMock.sent))
	}

	// Sweep while u-quiet is still in quiet hours (23:30 JST) and u-daily is not at 09:00 UTC (14:30 UTC).
	rep1, err := st.RunDigestSweep(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep1.SentEmails != 0 || rep1.SkippedQuietHours != 1 || rep1.SkippedNotDue != 1 {
		t.Fatalf("unexpected sweep 1 report: %+v", rep1)
	}

	// Advance to 23:30 UTC == 08:30 JST next morning (u-quiet out of quiet hours, u-daily still not at 09:00 UTC).
	clk.Set(time.Date(2026, 6, 15, 23, 30, 0, 0, time.UTC))
	rep2, err := st.RunDigestSweep(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.SentEmails != 1 || rep2.ItemsFlushed != 2 || rep2.SkippedNotDue != 1 {
		t.Fatalf("unexpected sweep 2 report: %+v", rep2)
	}
	if len(mailMock.sent) != 1 {
		t.Fatalf("expected 1 batched digest email, got %d", len(mailMock.sent))
	}
	if !strings.Contains(mailMock.sent[0].Subject, "通知摘要") || !strings.Contains(mailMock.sent[0].HTML, "Doc A") || !strings.Contains(mailMock.sent[0].HTML, "Doc B") {
		t.Fatalf("digest email content mismatch: subj=%q", mailMock.sent[0].Subject)
	}

	// Advance to 09:05 UTC next day -> u-daily is now due!
	clk.Set(time.Date(2026, 6, 16, 9, 5, 0, 0, time.UTC))
	rep3, err := st.RunDigestSweep(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep3.SentEmails != 1 || rep3.ItemsFlushed != 1 {
		t.Fatalf("unexpected sweep 3 report: %+v", rep3)
	}
	if len(mailMock.sent) != 2 || mailMock.sent[1].Recipient != "daily@kanri.example" {
		t.Fatalf("expected daily digest sent to daily@kanri.example, got %+v", mailMock.sent)
	}
}

func TestIMChannelsEncryptionRotationFanoutAndTest(t *testing.T) {
	ctx := t.Context()
	clk := &fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)}
	router := memstore.NewRouter(memstore.New("notif-im"), nil)
	rcfg := newFakeRuntimeCfg()
	rcfg.Set("site.branding", map[string]any{
		"siteName":      "Kanri",
		"publicBaseUrl": "https://docs.kanri.example",
	})
	rcfg.Set("notifications", map[string]any{
		"inAppEnabled":  true,
		"emailEnabled":  false,
		"pushEnabled":   false,
		"imEnabled":     true,
		"maxImChannels": 2,
	})

	k1, err := secrets.ParseKeyEntry("k1:first-master-secret-for-notifications", "k1")
	if err != nil {
		t.Fatal(err)
	}
	cipher1 := secrets.NewKeyringCipher(&k1, nil, "test", nil)
	enq := &fakeEnqueuer{}
	pushMock := &fakePushAndIM{}

	st := New(Deps{
		Handle:     router.For(OwnerID),
		Push:       pushMock,
		Enqueuer:   enq,
		RuntimeCfg: rcfg,
		Cipher:     cipher1,
		Clock:      clk,
	})

	ch1, err := st.CreateIMChannel(ctx, api.CreateIMChannelInput{
		Name:       "Approvals Bot",
		Provider:   push.IMProviderFeishu,
		WebhookURL: "https://open.feishu.cn/open-apis/bot/v2/hook/abc",
		Secret:     "my-feishu-signing-secret",
		SpaceID:    "sp-1",
		Events:     []string{"approval.*"},
	})
	if err != nil {
		t.Fatalf("CreateIMChannel: %v", err)
	}
	if !ch1.HasSecret || !ch1.Enabled || ch1.Provider != push.IMProviderFeishu {
		t.Fatalf("unexpected channel: %+v", ch1)
	}

	// Verify stored secret is AES-GCM envelope encrypted!
	ds, _ := st.ds()
	var rawDoc imChannelDoc
	if found, err := ds.Collection(colIMChannels).FindOne(ctx, datastore.Eq("channelId", ch1.ChannelID), &rawDoc); err != nil || !found {
		t.Fatalf("raw channel lookup: found=%v err=%v", found, err)
	}
	if !strings.HasPrefix(rawDoc.SecretEncrypted, secrets.EnvelopePrefix+"k1:") {
		t.Fatalf("expected encrypted secret prefixed with enc:v1:k1:, got %q", rawDoc.SecretEncrypted)
	}

	// Enforce maxImChannels=2 quota.
	if _, err := st.CreateIMChannel(ctx, api.CreateIMChannelInput{
		Name:       "Slack Alerts",
		Provider:   push.IMProviderSlack,
		WebhookURL: "https://hooks.slack.com/services/T0/B0/XYZ",
		Events:     []string{"comment.*"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateIMChannel(ctx, api.CreateIMChannelInput{
		Name:       "Third Bot",
		Provider:   push.IMProviderTeams,
		WebhookURL: "https://outlook.office.com/webhook/1",
	}); !errors.Is(err, api.ErrLimitReached) {
		t.Fatalf("expected ErrLimitReached, got %v", err)
	}

	// Rotate envelope encryption from k1 -> k2!
	k2, err := secrets.ParseKeyEntry("k2:second-master-secret-for-notifications", "k2")
	if err != nil {
		t.Fatal(err)
	}
	st.cipher = secrets.NewKeyringCipher(&k2, []secrets.KeyEntry{k1}, "test-rotated", nil)
	rotRes, err := st.RotateEnvelopes(ctx)
	if err != nil {
		t.Fatalf("RotateEnvelopes: %v", err)
	}
	if rotRes.Target != "notifications-im" || rotRes.Scanned != 2 || rotRes.Rotated != 1 || rotRes.Failed != 0 {
		t.Fatalf("unexpected rotation result: %+v", rotRes)
	}
	if _, err := ds.Collection(colIMChannels).FindOne(ctx, datastore.Eq("channelId", ch1.ChannelID), &rawDoc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rawDoc.SecretEncrypted, secrets.EnvelopePrefix+"k2:") {
		t.Fatalf("expected rotated secret under k2, got %q", rawDoc.SecretEncrypted)
	}

	// Dispatch matching approval event -> enqueues notifications.deliver-im for ch1 only!
	if err := st.Dispatch(ctx, api.NotifyInput{
		RecipientAccountID: "u1",
		Kind:               "approval.submitted",
		Title:              "Publish Policy",
		Body:               "Needs review",
		SpaceID:            "sp-1",
		NodeID:             "n-77",
		ResourceID:         "apr-77",
		ActorAccountID:     "u-author",
	}); err != nil {
		t.Fatal(err)
	}
	if len(enq.reqs) != 1 || enq.reqs[0].Kind != "notifications.deliver-im" || enq.reqs[0].Queue != jobs.QueueGeneral {
		t.Fatalf("expected 1 notifications.deliver-im job, got %+v", enq.reqs)
	}

	// Execute DeliverIMJob -> verifies decrypted secret and ActionURL deep link!
	if err := st.DeliverIMJob(ctx, enq.reqs[0].Payload); err != nil {
		t.Fatalf("DeliverIMJob: %v", err)
	}
	if len(pushMock.imSent) != 1 {
		t.Fatalf("expected 1 IM card delivered, got %d", len(pushMock.imSent))
	}
	sentIM := pushMock.imSent[0]
	if sentIM.target.Secret != "my-feishu-signing-secret" {
		t.Fatalf("decrypted IM secret = %q, want my-feishu-signing-secret", sentIM.target.Secret)
	}
	if sentIM.msg.ActionURL != "https://docs.kanri.example/s/sp-1/node/n-77?approvalId=apr-77" {
		t.Fatalf("IM ActionURL = %q", sentIM.msg.ActionURL)
	}

	// TestIMChannel returns structured attempt and records lastStatus.
	att, err := st.TestIMChannel(ctx, ch1.ChannelID, "Ping", "Hello IM")
	if err != nil {
		t.Fatalf("TestIMChannel: %v", err)
	}
	if !att.Delivered || att.Channel != "im:feishu" {
		t.Fatalf("unexpected test IM attempt: %+v", att)
	}
}
