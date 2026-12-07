package challenge

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

type failedExtraction struct{}

func (*failedExtraction) Error() string { panic("formatted private error") }
func (*failedExtraction) As(any) bool   { panic("provider extraction failed") }

func TestReserveEmailOnlyRetriesDuplicateKeys(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		calls int
	}{
		{"wrapped_duplicate", errors.Join(datastore.ErrDuplicateKey), 4},
		{"unavailable", errors.Join(datastore.ErrUnavailable), 1},
		{"unprintable", &failedExtraction{}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := memds.NewStore("retry")
			calls := 0
			st.SetTxHook(func(context.Context, func(context.Context) error) error {
				calls++
				return tc.err
			})
			router := memds.NewRouter(st)
			service := &Challenges{Handle: router.For(store.OwnerID)}
			restore, err := service.ReserveEmail(t.Context(), store.EmailReservationInput{Owner: "sample"}, time.Now, nil)
			if restore != nil || err == nil || calls != tc.calls {
				t.Fatalf("wrong retry disposition calls=%d want=%d err=%v", calls, tc.calls, err)
			}
			if tc.calls == 1 && err != tc.err {
				t.Fatal("replaced the transaction provider error")
			}
		})
	}
}

type waitFunc func(context.Context, time.Duration) error

func (f waitFunc) Wait(ctx context.Context, d time.Duration) error { return f(ctx, d) }

func TestDuplicateReservationWaitUsesCallingDeadline(t *testing.T) {
	st := memds.NewStore("wait")
	txCalls := 0
	st.SetTxHook(func(context.Context, func(context.Context) error) error {
		txCalls++
		return datastore.ErrDuplicateKey
	})
	router := memds.NewRouter(st)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	s := Challenges{Handle: router.For(store.OwnerID), Waiter: waitFunc(func(c context.Context, d time.Duration) error {
		calls++
		if c != ctx || d != time.Millisecond {
			t.Fatal("wrong wait boundary")
		}
		cancel()
		return c.Err()
	})}
	restore, err := s.ReserveEmail(ctx, store.EmailReservationInput{Owner: "sample"}, time.Now, nil)
	if restore != nil || !errors.Is(err, context.Canceled) || txCalls != 1 || calls != 1 {
		t.Fatal("canceled retry reached another transaction")
	}
}
