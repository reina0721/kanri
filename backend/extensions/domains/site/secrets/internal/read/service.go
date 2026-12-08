// Package read implements the language-agnostic secret-reading usecase with mandatory audit logging.
package read

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

// Failure classifies secret-reading outcomes without leaking provider errors or user prose.
type Failure uint8

const (
	None Failure = iota
	InvalidResource
	NotFound
	Unavailable
	InvalidPayload
)

type Result struct {
	Resource string
	Values   map[string]json.RawMessage
	Failure  Failure
	Err      error
}

type Service struct {
	Reader                       secrets.Reader
	Audit                        audit.Recorder
	LocalSigningSecretConfigured bool
}

var (
	readAction = audit.Define("secrets.read")
	listAction = audit.Define("secrets.list")
)

type LocalSecretStatus struct {
	Configured bool
	Source     string
}

type Overview struct {
	Configured         bool
	Provider           string
	Resources          []secrets.ResourceStatus
	LocalSigningSecret LocalSecretStatus
}

// ListOverview returns configured secret provider status, logical resource bindings, and rotation metadata.
func (s Service) ListOverview(ctx context.Context, actorAccountID string) (Overview, Failure, error) {
	if s.Audit == nil {
		return Overview{}, Unavailable, errors.New("audit recorder missing")
	}
	event := audit.Event{
		Action:  listAction,
		Actor:   audit.UUID(actorAccountID),
		Object:  audit.Ref("secret", "overview"),
		Outcome: audit.Succeeded,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	localSecret := LocalSecretStatus{
		Configured: s.LocalSigningSecretConfigured,
		Source:     "env",
	}
	out := Overview{
		Configured:         s.Reader != nil && s.Reader.Configured(),
		Provider:           "local_env",
		Resources:          []secrets.ResourceStatus{},
		LocalSigningSecret: localSecret,
	}
	if inspector, ok := s.Reader.(secrets.Inspector); ok {
		if p := inspector.Provider(); p != "" && p != "none" {
			out.Provider = p
		}
		names := inspector.ListResources()
		out.Resources = make([]secrets.ResourceStatus, 0, len(names))
		for _, name := range names {
			st, _ := inspector.DescribeResource(ctx, secrets.Resource(name))
			out.Resources = append(out.Resources, st)
		}
	}
	return out, None, nil
}

// Read validates resource, records mandatory audit events, and loads the bound JSON object.
func (s Service) Read(ctx context.Context, actorAccountID, resource string) Result {
	if !validResourceName(resource) {
		return Result{Resource: resource, Failure: InvalidResource}
	}
	event := audit.Event{
		Action: readAction,
		Actor:  audit.UUID(actorAccountID),
		Object: audit.Ref("secret_resource", resource),
	}
	if s.Audit == nil {
		return Result{Resource: resource, Failure: Unavailable, Err: errors.New("audit recorder missing")}
	}
	event.Outcome = audit.Allowed
	audit.Emit(ctx, s.Audit, event)
	event.Outcome = audit.Failed
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	if s.Reader == nil || !s.Reader.Configured() {
		return Result{Resource: resource, Failure: Unavailable}
	}
	text, err := s.Reader.ReadResource(ctx, secrets.Resource(resource))
	if err != nil {
		return Result{Resource: resource, Failure: Unavailable, Err: err}
	}
	if text.State != secrets.Present {
		event.Outcome = audit.Denied
		return Result{Resource: resource, Failure: NotFound}
	}
	values, err := decodeObject(text.Value)
	if err != nil {
		return Result{Resource: resource, Failure: InvalidPayload, Err: err}
	}
	event.Outcome = audit.Succeeded
	return Result{Resource: resource, Values: values, Failure: None}
}

func validResourceName(name string) bool {
	if len(name) == 0 || len(name) > 128 || strings.Contains(name, "..") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLower && !isDigit {
			return false
		}
		if !isLower && !isDigit && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func decodeObject(raw string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	var values map[string]json.RawMessage
	if err := dec.Decode(&values); err != nil || values == nil {
		return nil, errors.New("secret payload is not a JSON object")
	}
	var trailing json.RawMessage
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("secret payload has trailing tokens")
	}
	return values, nil
}
