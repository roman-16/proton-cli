package proton

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/profile"
)

var ErrUnauthorized error = unauthorized{}

type unauthorized struct{ profile profile.Name }

func (e unauthorized) Error() string {
	if e.profile.IsDefault() {
		return "Your session has expired."
	}
	return fmt.Sprintf("The session of profile %q has expired.", e.profile)
}

func (e unauthorized) Hints() []string { return []string{e.profile.SignIn()} }

func (unauthorized) ExitCode() int { return 2 }

func (unauthorized) Is(target error) bool {
	_, ok := target.(unauthorized)
	return ok
}

type NetworkError struct {
	Err     error
	Reached bool
}

func (e *NetworkError) Error() string { return "request failed: " + e.Err.Error() }
func (e *NetworkError) Unwrap() error { return e.Err }
func (e *NetworkError) ExitCode() int { return 5 }

type Unconfirmed struct{ Err error }

func (e *Unconfirmed) Error() string { return e.Err.Error() }
func (e *Unconfirmed) Unwrap() error { return e.Err }
func (e *Unconfirmed) ExitCode() int { return errs.ExitUnconfirmed }
func (e *Unconfirmed) Hints() []string {
	return []string{"check whether it happened before running it again."}
}

type renewalFailed struct{ error }

func (e renewalFailed) Unwrap() error { return e.error }

func unconfirmed(req Request, err error) error {
	var renewal renewalFailed
	if err == nil || repeatable(req) || errors.As(err, &renewal) {
		return err
	}
	var network *NetworkError
	var api *APIError
	if (errors.As(err, &network) && network.Reached) || (errors.As(err, &api) && api.HTTPStatus >= 500) {
		return &Unconfirmed{Err: err}
	}
	return err
}

type APIError struct {
	HTTPStatus int
	Code       int
	Message    string
	RawBody    []byte
	Wait       time.Duration
}

func (e *APIError) Hints() []string {
	if e.Wait <= 0 {
		return nil
	}
	return []string{"again in " + spoken(e.Wait)}
}

func (e *APIError) Error() string {
	if e.HTTPStatus == http.StatusTooManyRequests {
		return fmt.Sprintf("Proton is rate limiting this account: %s", e.Message)
	}
	if e.Code != 0 {
		return fmt.Sprintf("[HTTP %d] %d: %s", e.HTTPStatus, e.Code, e.Message)
	}
	return fmt.Sprintf("[HTTP %d] %s", e.HTTPStatus, e.Message)
}

// The codes Proton answers with when the thing named does not exist: an ID it
// does not recognise, a resource that is gone, a conversation in particular, and
// a Pass share this account no longer has. The web clients treat the first three
// as one answer (isNotExistError, packages/shared/lib/api/helpers/apiErrorHelper.ts)
// and the last as a removed share (PassErrorCode.DISABLED_SHARE).
//
// They arrive with HTTP 400 or 422, which on their own read as a bad request or a
// conflict, so the Proton code has the final say. Anything that matched no
// resource has to exit 3, because that is the code scripts branch on.
const (
	invalidIDCode            = 2061
	notFoundCode             = 2501
	conversationNotFoundCode = 20052
	disabledShareCode        = 300004
)

// invalidLoginCode is what Proton answers when the credentials are refused: a
// wrong password, or a wrong two-factor code. The web clients read the one code
// for both (PASSWORD_WRONG_ERROR, packages/shared/lib/api/auth.ts).
const invalidLoginCode = 8002

// wrongTOTPCode is what Proton answers when a two-factor code does not check
// out, wherever one is asked for (TOTP_WRONG_ERROR,
// packages/shared/lib/api/settings.ts).
const wrongTOTPCode = 12060

const wrongLinkPasswordCode = 2026

// jailedCode is Proton shutting an account out of something for a while, after
// deciding the traffic to it looked like abuse. It arrives under whichever
// status the endpoint answers with, and Proton's own clients read it as the
// rate limit it is, in the same breath as an HTTP 429
// (API_CUSTOM_ERROR_CODES.BANNED, packages/shared/lib/errors.ts).
const jailedCode = 2028

func Succeeded(code int) bool {
	switch code {
	case okCode, multiCode, acceptedCode:
		return true
	}
	return false
}

const (
	okCode       = 1000
	multiCode    = 1001
	acceptedCode = 1002
)

// The code Proton answers with when the name is already taken where it was to
// be written. The web clients read the same code to know a duplicate was found
// and ask what to do about it (useUploadFile.ts).
const (
	alreadyExistsCode        = 2500
	tooManyActiveFiltersCode = 50016
	invalidAddressCode       = 33101
	missingAddressCode       = 33102
	noSuchAddressCode        = 33103
)

// NoSuchAddress is how an address outside Proton answers a key lookup made with
// InternalOnly.
func NoSuchAddress(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == noSuchAddressCode
}

func NothingReaches(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Code == invalidAddressCode || apiErr.Code == missingAddressCode)
}

func RequestFailed(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var network *NetworkError
	var api *APIError
	var verify *HumanVerificationError
	return errors.As(err, &network) || (errors.As(err, &api) && !DoesNotExist(err)) ||
		errors.As(err, &verify) || errors.Is(err, ErrUnauthorized)
}

func DoesNotExist(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.Code {
	case invalidIDCode, notFoundCode, conversationNotFoundCode, disabledShareCode:
		return true
	}
	return apiErr.HTTPStatus == 404
}

func WrongTwoFactorCode(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == wrongTOTPCode
}

func WrongLinkPassword(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == wrongLinkPasswordCode
}

func AlreadyExists(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == alreadyExistsCode
}

// AtFilterLimit reports whether err is Proton refusing to have another filter
// running.
//
// It writes the filter anyway and leaves it turned off, so a caller can say that
// rather than let a refusal imply nothing happened. The refusal carries no ID,
// which is why the caller has to send somebody to the listing to find it.
func AtFilterLimit(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == tooManyActiveFiltersCode
}

func (e *APIError) ExitCode() int {
	switch e.Code {
	case invalidIDCode, notFoundCode, conversationNotFoundCode, disabledShareCode:
		return 3
	case invalidLoginCode, wrongTOTPCode:
		return 2
	case jailedCode:
		return 5
	}
	switch e.HTTPStatus {
	case 401, 403:
		return 2
	case 404:
		return 3
	case 409, 422:
		return 4
	case 429:
		// Proton asking for room is a server problem rather than something the
		// caller got wrong, and 5 is the code a script waits on.
		return 5
	}
	if e.HTTPStatus >= 500 {
		return 5
	}
	return 1
}

type HumanVerificationError struct {
	Token   string
	Methods []string
	WebURL  string
	Refused bool
}

func (e *HumanVerificationError) Error() string {
	return fmt.Sprintf("human verification required: %s", e.WebURL)
}

type hvDetails struct {
	HumanVerificationToken   string
	HumanVerificationMethods []string
	WebUrl                   string
}

func errorCode(body []byte) int {
	var env struct{ Code int }
	_ = json.Unmarshal(body, &env)
	return env.Code
}

func classifyErrorBody(status int, body []byte) (*HumanVerificationError, *APIError) {
	var env struct {
		Code    int
		Error   string
		Details *hvDetails
	}
	_ = json.Unmarshal(body, &env)
	if env.Code == 9001 && env.Details != nil {
		return &HumanVerificationError{
			Token:   env.Details.HumanVerificationToken,
			Methods: env.Details.HumanVerificationMethods,
			WebURL:  env.Details.WebUrl,
		}, nil
	}
	msg := env.Error
	if msg == "" {
		msg = httpStatusText(status)
	}
	return nil, &APIError{HTTPStatus: status, Code: env.Code, Message: msg, RawBody: body}
}

// responseError is the refusal a response carries, or nil when it carries none.
//
// Both halves of the answer have a say. Proton names its own reason in a code,
// and the thousands are the ways of succeeding: 1000 done, 1001 a response per
// item, 1002 accepted and being carried out in the background (which is how
// restoring a revision answers, and what the web client's own type says it
// means). Anything else is a refusal, whatever the status line said. And the
// status line has the say when there is no code to read at all - an HTML error
// page from the edge carries none - which is what keeps a bad moment upstream
// from being reported as unreadable JSON.
//
// The status the answer arrived with is kept on the error, because that is what
// separates Proton failing from Proton refusing, and it is the difference between
// telling somebody to wait and telling them they are wrong.
func responseError(resp *Response) error {
	if resp.Status >= 200 && resp.Status < 300 {
		var env struct{ Code int }
		if json.Unmarshal(resp.Body, &env) != nil || env.Code == 0 || Succeeded(env.Code) {
			return nil
		}
	}
	hvErr, apiErr := resp.refusal()
	if hvErr != nil {
		return hvErr
	}
	return apiErr
}
