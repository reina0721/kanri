// Package identityfixture implements external identity, username and proof providers for one release.
package identityfixture

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

type Subject = struct {
	UUID string
	UID  *int64
}
type observed struct {
	constructed atomic.Int32
	checked     atomic.Bool
}

type sessionProvider struct{ observed *observed }
type nameProvider struct{ observed *observed }
type proofProvider struct{ observed *observed }
type Subjects struct{ get func() *sessionProvider }
type Names struct{ get func() *nameProvider }
type Proofs struct{ get func() *proofProvider }

func (s *Subjects) ValidSession(_ context.Context, p Subject, token string) (bool, error) {
	s.get().observed.checked.Store(p.UID != nil && *p.UID == 7 && token == "session")
	return false, nil
}
func (*Subjects) ProfileAccount(context.Context, Subject, string) (string, int64, error) {
	return "", 0, errors.New("unexpected profile lookup")
}
func (*Subjects) HintUUID(context.Context, int64, string) (string, error) {
	return "", errors.New("unexpected hint")
}
func (*Subjects) TargetUUID(context.Context, float64) (string, error) {
	return "", errors.New("unexpected target")
}
func (*Subjects) UIDs(context.Context, []float64) ([]struct {
	UID  int64
	UUID string
}, error) {
	return nil, errors.New("unexpected batch lookup")
}

func (n *Names) NameAvailable(_ context.Context, name, exclude string) (bool, error) {
	n.get().observed.checked.Store(name == "sample" && exclude == "")
	return true, nil
}

func (*Proofs) VerifyEmail(context.Context, string, string, string) error {
	return errors.New("private-proof-provider-fixture")
}
func (*Proofs) VerifyAccount(context.Context, string, string, string, string) error {
	return errors.New("unexpected session proof consumption")
}

type opaqueProofFailure struct{}

func (opaqueProofFailure) Error() string { panic("private-proof-provider-fixture") }

func (*Proofs) VerifyLoginTOTP(context.Context, string, string, string) error {
	return opaqueProofFailure{}
}
func (p *Proofs) StateByEmail(_ context.Context, email string) api.FactorState {
	p.get().observed.checked.Store(email == "user@example.test")
	return api.FactorState{Condition: api.FactorDisabled}
}
func (*Proofs) StateBySession(context.Context, string, string) api.FactorState {
	return api.FactorState{Condition: api.FactorSessionUnavailable}
}

type Instances struct {
	subjects *Subjects
	names    *Names
	proofs   *Proofs
	traces   [3]observed
}

func Register() (*Subjects, *Names, *Proofs, *Instances, error) {
	x := &Instances{}
	x.subjects = &Subjects{sync.OnceValue(func() *sessionProvider {
		x.traces[0].constructed.Add(1)
		return &sessionProvider{&x.traces[0]}
	})}
	x.names = &Names{sync.OnceValue(func() *nameProvider {
		x.traces[1].constructed.Add(1)
		return &nameProvider{&x.traces[1]}
	})}
	x.proofs = &Proofs{sync.OnceValue(func() *proofProvider {
		x.traces[2].constructed.Add(1)
		return &proofProvider{&x.traces[2]}
	})}
	return x.subjects, x.names, x.proofs, x, nil
}

type SessionConsumer interface {
	ValidSession(context.Context, Subject, string) (bool, error)
}
type NameConsumer interface {
	NameAvailable(context.Context, string, string) (bool, error)
}
type ProofConsumer interface {
	VerifyEmail(context.Context, string, string, string) error
}
type Consumer struct {
	Session SessionConsumer
	Names   NameConsumer
	Proofs  ProofConsumer
	Created *Instances
}

func RegisterObserver(out transport.Routes, c Consumer) error {
	const id = "GET /identity-replacement/observed"
	return out.AddRoute(transport.Route{ID: id, Method: "GET", Path: "/identity-replacement/observed", OperationOwner: "identity-observer", OperationName: id, Handle: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x := c.Created
		values := struct {
			Counts  [3]int32
			Checked [3]bool
			Same    [3]bool
		}{
			Counts:  [3]int32{x.traces[0].constructed.Load(), x.traces[1].constructed.Load(), x.traces[2].constructed.Load()},
			Checked: [3]bool{x.traces[0].checked.Load(), x.traces[1].checked.Load(), x.traces[2].checked.Load()},
			Same:    [3]bool{c.Session == x.subjects, c.Names == x.names, c.Proofs == x.proofs},
		}
		_ = json.NewEncoder(w).Encode(values)
	})})
}
