package sessionguard

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/api"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/guard"
)

type SessionResolvers struct{ resolve access.SessionResolver }
type DirectSessionResolvers struct{ resolve access.DirectSessionResolver }
type PermissionChecks struct{ check access.PermissionCheck }
type DirectPermissionChecks struct{ check access.DirectPermissionCheck }
type ComplianceEvaluators struct{ eval access.ComplianceEvaluator }
type PATResolvers struct{ resolve access.PATResolver }
type ServiceTokenResolvers struct{ resolve access.ServiceTokenResolver }
type CapabilityGuards struct{ guard access.CapabilityGuard }
type CaptchaGuards struct{ guard access.CaptchaGuard }
type LevelGuards struct{ guard access.LevelGuard }

func NewSessionResolvers() *SessionResolvers                                 { return &SessionResolvers{} }
func NewDirectSessionResolvers() *DirectSessionResolvers                     { return &DirectSessionResolvers{} }
func NewPermissionChecks() *PermissionChecks                                 { return &PermissionChecks{} }
func NewDirectPermissionChecks() *DirectPermissionChecks                     { return &DirectPermissionChecks{} }
func NewComplianceEvaluators() *ComplianceEvaluators                         { return &ComplianceEvaluators{} }
func NewPATResolvers() *PATResolvers                                         { return &PATResolvers{} }
func NewServiceTokenResolvers() *ServiceTokenResolvers                       { return &ServiceTokenResolvers{} }
func NewCapabilityGuards() *CapabilityGuards                                 { return &CapabilityGuards{} }
func NewCaptchaGuards() *CaptchaGuards                                       { return &CaptchaGuards{} }
func NewLevelGuards() *LevelGuards                                           { return &LevelGuards{} }
func (*SessionResolvers) Identity(access.SessionResolver) string             { return "session-resolver" }
func (*DirectSessionResolvers) Identity(access.DirectSessionResolver) string { return "direct-session-resolver" }
func (*PermissionChecks) Identity(access.PermissionCheck) string             { return "permission-check" }
func (*DirectPermissionChecks) Identity(access.DirectPermissionCheck) string { return "direct-permission-check" }
func (*ComplianceEvaluators) Identity(access.ComplianceEvaluator) string     { return "compliance-evaluator" }
func (*PATResolvers) Identity(access.PATResolver) string                     { return "pat-resolver" }
func (*ServiceTokenResolvers) Identity(access.ServiceTokenResolver) string   { return "service-token-resolver" }
func (*CapabilityGuards) Identity(access.CapabilityGuard) string             { return "capability-guard" }
func (*CaptchaGuards) Identity(access.CaptchaGuard) string                   { return "captcha-guard" }
func (*LevelGuards) Identity(access.LevelGuard) string                       { return "level-guard" }

func (s *SessionResolvers) AddResolver(r access.SessionResolver) error {
	if r == nil || s.resolve != nil {
		return errors.New("missing or duplicate session resolver")
	}
	s.resolve = r
	return nil
}

func (s *DirectSessionResolvers) AddDirectResolver(r access.DirectSessionResolver) error {
	if r == nil || s.resolve != nil {
		return errors.New("missing or duplicate direct session resolver")
	}
	s.resolve = r
	return nil
}

func (s *PermissionChecks) AddPermissionCheck(c access.PermissionCheck) error {
	if c == nil || s.check != nil {
		return errors.New("missing or duplicate permission check")
	}
	s.check = c
	return nil
}

func (s *DirectPermissionChecks) AddDirectPermissionCheck(c access.DirectPermissionCheck) error {
	if c == nil || s.check != nil {
		return errors.New("missing or duplicate direct permission check")
	}
	s.check = c
	return nil
}

func (s *ComplianceEvaluators) AddComplianceEvaluator(e access.ComplianceEvaluator) error {
	if e == nil || s.eval != nil {
		return errors.New("missing or duplicate compliance evaluator")
	}
	s.eval = e
	return nil
}

func (s *PATResolvers) AddPATResolver(r access.PATResolver) error {
	if r == nil || s.resolve != nil {
		return errors.New("missing or duplicate pat resolver")
	}
	s.resolve = r
	return nil
}

func (s *ServiceTokenResolvers) AddServiceTokenResolver(r access.ServiceTokenResolver) error {
	if r == nil || s.resolve != nil {
		return errors.New("missing or duplicate service token resolver")
	}
	s.resolve = r
	return nil
}

func (s *CapabilityGuards) AddCapabilityGuard(g access.CapabilityGuard) error {
	if g == nil || s.guard != nil {
		return errors.New("missing or duplicate capability guard")
	}
	s.guard = g
	return nil
}

func (s *CaptchaGuards) AddCaptchaGuard(g access.CaptchaGuard) error {
	if g == nil || s.guard != nil {
		return errors.New("missing or duplicate captcha guard")
	}
	s.guard = g
	return nil
}

func (s *LevelGuards) AddLevelGuard(g access.LevelGuard) error {
	if g == nil || s.guard != nil {
		return errors.New("missing or duplicate level guard")
	}
	s.guard = g
	return nil
}

type ProofInputs struct {
	SessionResolvers       *SessionResolvers
	DirectSessionResolvers *DirectSessionResolvers
	PermissionChecks       *PermissionChecks
	DirectPermissionChecks *DirectPermissionChecks
	ComplianceEvaluators   *ComplianceEvaluators
	PATResolvers           *PATResolvers
	ServiceTokenResolvers  *ServiceTokenResolvers
	CapabilityGuards       *CapabilityGuards
	CaptchaGuards          *CaptchaGuards
	LevelGuards            *LevelGuards
	Audit                  audit.Recorder
	Admission              admission.Policy
	Responder              transport.Responder
	Clock                  clock.Source
	Cookies                api.CookiePolicy
}

func BindProofs(in ProofInputs) (result *api.Auth, err error) {
	if in.SessionResolvers == nil || in.SessionResolvers.resolve == nil || in.PermissionChecks == nil || in.PermissionChecks.check == nil {
		return nil, errors.New("sessionguard requires session resolver and permission check")
	}
	var directRes access.DirectSessionResolver
	if in.DirectSessionResolvers != nil {
		directRes = in.DirectSessionResolvers.resolve
	}
	var directPerm access.DirectPermissionCheck
	if in.DirectPermissionChecks != nil {
		directPerm = in.DirectPermissionChecks.check
	}
	var compliance access.ComplianceEvaluator
	if in.ComplianceEvaluators != nil {
		compliance = in.ComplianceEvaluators.eval
	}
	var patRes access.PATResolver
	if in.PATResolvers != nil {
		patRes = in.PATResolvers.resolve
	}
	var saRes access.ServiceTokenResolver
	if in.ServiceTokenResolvers != nil {
		saRes = in.ServiceTokenResolvers.resolve
	}
	var capGuard access.CapabilityGuard
	if in.CapabilityGuards != nil {
		capGuard = in.CapabilityGuards.guard
	}
	var captchaGuard access.CaptchaGuard
	if in.CaptchaGuards != nil {
		captchaGuard = in.CaptchaGuards.guard
	}
	var levelGuard access.LevelGuard
	if in.LevelGuards != nil {
		levelGuard = in.LevelGuards.guard
	}
	return guard.NewModernAuthWithOptions(guard.Options{
		Resolver:            in.SessionResolvers.resolve,
		DirectResolver:      directRes,
		PermCheck:           in.PermissionChecks.check,
		DirectPerm:          directPerm,
		ComplianceEvaluator: compliance,
		PATResolver:          patRes,
		ServiceTokenResolver: saRes,
		CapabilityGuard:     capGuard,
		CaptchaGuard:        captchaGuard,
		LevelGuard:          levelGuard,
		Recorder:            in.Audit,
		Policy:              in.Admission,
		Responder:           in.Responder,
		Clock:               in.Clock,
		Cookies:             in.Cookies,
	}), nil
}
