package dependency

import (
	"context"
	"errors"
	"fmt"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	port "github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type section map[string]string

func (s section) Lookup(key string) (string, bool) { v, ok := s[key]; return v, ok }

type observation struct {
	telemetry.Observer
	samples []telemetry.Sample
}

func (o *observation) Record(_ context.Context, s telemetry.Sample) { o.samples = append(o.samples, s) }

func provider(t *testing.T, env section, obs telemetry.Observer) testGates {
	t.Helper()
	f, err := Register(Inputs{Observer: obs})
	if err != nil {
		t.Fatal(err)
	}
	gates := testGates{}
	for _, spec := range []struct{ purpose, key string }{
		{"image.sign", "IMAGE_SIGNING_DEPENDENCY_POLICY"},
		{"video.upload", "VIDEO_UPLOAD_DEPENDENCY_POLICY"},
		{"video.index", "VIDEO_INDEX_DEPENDENCY_POLICY"},
		{"secret.read", "SECRET_READ_DEPENDENCY_POLICY"},
		{"mail.deliver", "EMAIL_DELIVERY_DEPENDENCY_POLICY"},
	} {
		p, err := port.LoadPolicy(env, spec.key)
		if err != nil {
			t.Fatal(err)
		}
		gates[spec.purpose], err = f.Open(port.Descriptor{Purpose: spec.purpose}, p)
		if err != nil {
			t.Fatal(err)
		}
	}
	return gates
}

type testGates map[string]port.Gate

func (g testGates) Channel(name string) port.Gate { return g[name] }

func admit(t *testing.T, ctx context.Context, gate port.Gate) (context.Context, func(bool)) {
	t.Helper()
	child, finish, err := port.Begin(ctx, gate)
	if err != nil {
		t.Fatal("unexpected admission error", err)
	}
	return child, finish
}

func rejection(t *testing.T, ctx context.Context, gate port.Gate) {
	t.Helper()
	if _, _, err := port.Begin(ctx, gate); err == nil {
		t.Fatal("expected rejection")
	}
}

func TestChannelSettingsAreStrictAndErrorsRevealOnlyTheKey(t *testing.T) {
	const key = "VIDEO_UPLOAD_DEPENDENCY_POLICY"
	for _, raw := range []string{
		" ", "null", "[]", "42", "{}{}", `{"Timeout":"1s"}`, `{"secret-fixture":"bad"}`,
		`{"timeout":"-1s"}`, `{"timeout":"secret-fixture"}`, `{"timeout":2}`, `{"timeout":null}`,
		`{"maxInFlight":1.5}`, `{"maxInFlight":-1}`, `{"maxInFlight":"8"}`, `{"maxInFlight":2147483648}`,
		`{"timeout":"1s","timeout":"2s"}`, `{"failures":1}`, `{"openFor":"10s"}`,
	} {
		_, err := port.LoadPolicy(section{key: raw}, key)
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != key || strings.Contains(err.Error(), "secret-fixture") {
			t.Fatal("malformed policy did not produce a safe field error")
		}
	}
	for _, value := range []string{"", "{}", `{"timeout":"0","maxInFlight":0,"failures":0,"openFor":"0s"}`, `{"timeout":"50ms","maxInFlight":2,"failures":3,"openFor":"5s"}`} {
		if _, err := port.LoadPolicy(section{key: value}, key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestManifestMatchesConsumedPolicies(t *testing.T) {
	var m spi.Manifest
	if err := manifestfile.Read("extension.json", &m); err != nil || len(m.Units) != 1 {
		t.Fatal("invalid channel manifest")
	}
	if len(m.Units[0].Config) != 0 || m.Units[0].Load != "" {
		t.Fatal("adapter configuration leaked into the system factory")
	}
}

func TestChannelAdmissionAndInstanceIsolation(t *testing.T) {
	env := section{"IMAGE_SIGNING_DEPENDENCY_POLICY": `{"maxInFlight":1}`}
	o := new(observation)
	first, second := provider(t, env, o), provider(t, env, nil)
	for _, name := range []string{"image.sign", "video.upload", "video.index", "secret.read", "mail.deliver"} {
		if first.Channel(name) == nil {
			t.Fatal("missing fixed channel", name)
		}
	}
	if first.Channel("private-fixture") != nil {
		t.Fatal("unknown name created an unbounded channel")
	}
	gate := first.Channel("image.sign")
	ctx, cancel := context.WithCancel(t.Context())
	child, end := admit(t, ctx, gate)
	if child != ctx {
		t.Fatal("limit without a timeout changed the deadline")
	}
	cancel()
	rejection(t, t.Context(), first.Channel("image.sign")) // The canceled I/O still holds its slot until the owner returns.
	_, independent := admit(t, t.Context(), second.Channel("image.sign"))
	_, other := admit(t, t.Context(), first.Channel("video.upload"))
	independent(false)
	other(false)
	end(true)
	end(true)
	_, next := admit(t, t.Context(), gate)
	next(false)
	_, _, err := gate.Begin(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatal("already canceled work acquired a configured slot")
	}
	var outcomes []string
	for _, s := range o.samples {
		if s.Signal != "dependency.gate" || s.Duration < 0 {
			t.Fatal("invalid channel measurement")
		}
		outcomes = append(outcomes, s.Operation+"/"+s.Outcome)
	}
	want := []string{"image.sign/limited", "video.upload/ok", "image.sign/canceled", "image.sign/ok", "image.sign/canceled"}
	if !slices.Equal(outcomes, want) {
		t.Fatal("wrong gate outcomes", outcomes)
	}
	empty := provider(t, nil, nil)
	for _, g := range []port.Gate{nil, empty.Channel("mail.deliver")} {
		n := testing.AllocsPerRun(100, func() {
			child, end, err := port.Begin(ctx, g)
			if child != ctx || err != nil {
				t.Fatal("unconfigured channel changed existing cancellation semantics")
			}
			end(true)
		})
		if n != 0 {
			t.Fatal("unconfigured channel allocated per operation", n)
		}
	}
}

func TestBreakerExclusionsAndOneHalfOpenTrial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := new(observation)
		c := provider(t, section{"EMAIL_DELIVERY_DEPENDENCY_POLICY": `{"failures":2,"openFor":"1s","maxInFlight":4}`}, o)
		g := c.Channel("mail.deliver")
		fail := func() {
			_, end := admit(t, t.Context(), g)
			end(true)
		}
		fail()
		canceled := func() {
			ctx, cancel := context.WithCancel(t.Context())
			_, end := admit(t, ctx, g)
			cancel()
			end(true)
		}
		canceled() // neither resets nor increments consecutive upstream failures
		fail()
		rejection(t, t.Context(), g)
		time.Sleep(time.Second + 1)
		trial, abandon := context.WithCancel(t.Context())
		_, end := admit(t, trial, g)
		rejection(t, t.Context(), g)
		abandon()
		end(true)
		_, end = admit(t, t.Context(), g) // excluded trial may be replaced
		rejection(t, t.Context(), g)
		end(true) // failed replacement reopens
		rejection(t, t.Context(), g)
		time.Sleep(time.Second + 1)
		_, end = admit(t, t.Context(), g)
		end(false) // success closes; two independent admissions fit again
		_, one := admit(t, t.Context(), g)
		_, two := admit(t, t.Context(), g)
		one(false)
		two(false)
		var results []string
		for _, s := range o.samples {
			results = append(results, s.Outcome)
		}
		if !slices.Equal(results, []string{"failed", "canceled", "failed", "open", "open", "canceled", "open", "failed", "open", "ok", "ok", "ok"}) {
			t.Fatal("wrong breaker transitions", results)
		}
	})
}

func TestChannelTimeoutAndShorterParentDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := new(observation)
		c := provider(t, section{"SECRET_READ_DEPENDENCY_POLICY": `{"timeout":"2s","failures":1,"openFor":"4s"}`}, o)
		g := c.Channel("secret.read")
		parent, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		ctx, finish := admit(t, parent, g)
		deadline, _ := parent.Deadline()
		if d, ok := ctx.Deadline(); !ok || !d.Equal(deadline) {
			t.Fatal("channel extended caller deadline")
		}
		<-ctx.Done()
		finish(true)
		// A caller deadline did not trip the breaker. The channel's own timeout does,
		// even when the parent is canceled after the earlier channel deadline.
		parent, cancel = context.WithCancel(t.Context())
		ctx, finish = admit(t, parent, g)
		<-ctx.Done()
		cancel()
		finish(true)
		rejection(t, t.Context(), g)
		if len(o.samples) != 3 || o.samples[0].Outcome != "timeout" || o.samples[1].Outcome != "timeout" || o.samples[2].Outcome != "open" {
			t.Fatal("incorrect timeout attribution")
		}
	})
}

func TestConfirmedSMTPDeliverySurvivesBudgetExpiryDuringQuit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := new(observation)
		g := provider(t, section{"EMAIL_DELIVERY_DEPENDENCY_POLICY": `{"timeout":"1s","failures":1,"openFor":"30s"}`}, o).Channel("mail.deliver")
		ctx, afterQuit := admit(t, t.Context(), g)
		// SMTP already received its final DATA acknowledgement. QUIT can still
		// outlive the budget, but the adapter reports the confirmed delivery.
		<-ctx.Done()
		afterQuit(false)
		_, deliverNext := admit(t, t.Context(), g)
		deliverNext(false)
		if len(o.samples) != 2 || o.samples[0].Outcome != "ok" || o.samples[1].Outcome != "ok" {
			t.Fatal("a confirmed delivery tripped the circuit during cleanup")
		}
	})
}

func TestConcurrentCallersShareAdmissionAndHalfOpenProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := provider(t, section{"VIDEO_INDEX_DEPENDENCY_POLICY": `{"maxInFlight":3,"failures":1,"openFor":"1s"}`}, nil)
		borrow := func() []func(bool) {
			all := make(chan func(bool), 32)
			var callers sync.WaitGroup
			for range cap(all) {
				callers.Go(func() {
					_, finish, err := c.Channel("video.index").Begin(t.Context())
					if err == nil {
						all <- finish
					}
				})
			}
			callers.Wait()
			close(all)
			var held []func(bool)
			for finish := range all {
				held = append(held, finish)
			}
			return held
		}
		held := borrow()
		if len(held) != 3 {
			t.Fatal("concurrent callers exceeded or missed the shared three slots")
		}
		held[0](true)
		held[1](false)
		held[2](false)
		time.Sleep(time.Second + 1)
		trials := borrow()
		if len(trials) != 1 {
			t.Fatal("expected one concurrent half-open trial")
		}
		var duplicateCompletions sync.WaitGroup
		for range 16 {
			duplicateCompletions.Go(func() { trials[0](false) })
		}
		duplicateCompletions.Wait()
		recovered := borrow()
		if len(recovered) != 3 {
			t.Fatal("duplicate completions corrupted the recovered channel")
		}
		for _, done := range recovered {
			done(false)
		}
	})
}
func TestFactoryAcceptsOnlyBoundedDistinctPurposes(t *testing.T) {
	f, err := Register(Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []port.Descriptor{{}, {Purpose: "GET /customer/999"}, {Purpose: "bad/value"}} {
		if _, err = f.Open(d, port.Policy{}); err == nil {
			t.Fatal("invalid operation accepted", d)
		}
	}
	d := port.Descriptor{Purpose: "catalog.lookup"}
	if _, err = f.Open(d, port.Policy{Timeout: -1}); err == nil {
		t.Fatal("negative budget accepted")
	}
	if _, err = f.Open(d, port.Policy{}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Open(d, port.Policy{}); err == nil {
		t.Fatal("duplicate")
	}
	for i := 1; i < port.MaxOperations; i++ {
		if _, err = f.Open(port.Descriptor{Purpose: fmt.Sprintf("test.op%d", i)}, port.Policy{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = f.Open(port.Descriptor{Purpose: "overflow"}, port.Policy{}); err == nil {
		t.Fatal("capacity exceeded")
	}
	if _, err = port.Open(nil, d, port.Policy{MaxInFlight: 1}); err == nil {
		t.Fatal("a configured budget disappeared with its provider")
	}
}

func TestOpenReusableAndNormalizeScopedName(t *testing.T) {
	f, err := Register(Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	purpose := port.NormalizeScopedName("storage.objects.", "my_very_long_s3_store_identifier_exceeding_forty_eight_chars")
	if !port.ValidName(purpose) {
		t.Fatalf("expected valid normalized purpose, got %q", purpose)
	}
	g1, err := port.OpenReusable(f, port.Descriptor{Purpose: purpose}, port.Policy{})
	if err != nil {
		t.Fatalf("first OpenReusable failed: %v", err)
	}
	g2, err := port.OpenReusable(f, port.Descriptor{Purpose: purpose}, port.Policy{})
	if err != nil {
		t.Fatalf("second OpenReusable should reuse existing gate, got: %v", err)
	}
	if g1 != g2 {
		t.Fatal("expected OpenReusable to return the same gate instance")
	}
}
