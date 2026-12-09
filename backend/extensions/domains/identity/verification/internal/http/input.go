package factorhttp

import (
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type Guard interface {
	RequireBearerOnly(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type ConfirmTOTPRequest struct {
	OTPAuth  string `json:"otpAuth"`
	TOTPCode string `json:"totpCode"`
}

type DisableTOTPRequest struct {
	Password string `json:"password"`
	TOTPCode string `json:"totpCode"`
}

type DisableEmail2FARequest struct {
	Password         string `json:"password"`
	VerificationCode string `json:"verificationCode"`
}

type SendEmailCodeRequest struct {
	Email   string `json:"email"`
	Purpose string `json:"purpose"`
}

type SendBoundEmailCodeRequest struct {
	Purpose string `json:"purpose"`
}

func route(out transport.Routes, method, path string, h http.HandlerFunc) error {
	id := method + " " + path
	return out.AddRoute(transport.Route{
		ID:             id,
		Method:         method,
		Path:           path,
		OperationOwner: "verification",
		OperationName:  id,
		Handle:         h,
	})
}
