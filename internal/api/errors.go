// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"
)

// apiError is ntfy's error shape: {"code":40007,"http":400,"error":"..."}.
// Codes and wording mirror ntfy v2.38.2 as observed in the golden run
// (docs/ntfy-compat.md). ntfy also sends a "link" to its own docs; Skirl
// leaves it out until it has an API reference of its own, except for the
// template errors, which keep ntfy's link to its templating docs
// (template.go; docs/help/errors.md).
type apiError struct {
	Code    int    `json:"code"`
	HTTP    int    `json:"http"`
	Message string `json:"error"`
	Link    string `json:"link,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

// with returns a copy with detail appended, as ntfy does for actions:
// "invalid request: actions invalid; parameter 'label' is required".
func (e *apiError) with(detail string) *apiError {
	c := *e
	c.Message += "; " + detail
	return &c
}

// ntfy's codes.
var (
	// E-mail and calls are not configurable in Skirl, so they get ntfy's
	// answers for a server without them.
	errEmailDisabled = &apiError{Code: 40001, HTTP: http.StatusBadRequest, Message: "e-mail notifications are not enabled"}
	errCallDisabled  = &apiError{Code: 40032, HTTP: http.StatusBadRequest, Message: "invalid request: calling is disabled"}

	errPriorityInvalid   = &apiError{Code: 40007, HTTP: http.StatusBadRequest, Message: "invalid priority parameter"}
	errSinceInvalid      = &apiError{Code: 40008, HTTP: http.StatusBadRequest, Message: "invalid since parameter"}
	errTopicInvalid      = &apiError{Code: 40009, HTTP: http.StatusBadRequest, Message: "invalid request: topic invalid"}
	errTopicDisallowed   = &apiError{Code: 40010, HTTP: http.StatusBadRequest, Message: "invalid request: topic name is not allowed"}
	errWebSocketMissing  = &apiError{Code: 40016, HTTP: http.StatusBadRequest, Message: "invalid request: client not using the websocket protocol"}
	errActionsInvalid    = &apiError{Code: 40018, HTTP: http.StatusBadRequest, Message: "invalid request: actions invalid"}
	errIconInvalid       = &apiError{Code: 40021, HTTP: http.StatusBadRequest, Message: "invalid request: icon URL is invalid"}
	errJSONInvalid       = &apiError{Code: 40024, HTTP: http.StatusBadRequest, Message: "invalid request: request body must be valid JSON"}
	errSequenceIDInvalid = &apiError{Code: 40049, HTTP: http.StatusBadRequest, Message: "invalid request: sequence ID invalid"}
	errTitleTooLarge     = &apiError{Code: 40057, HTTP: http.StatusBadRequest, Message: "invalid request: title is too large"}
	errTagsTooLarge      = &apiError{Code: 40058, HTTP: http.StatusBadRequest, Message: "invalid request: tags are too large"}
	errTooManyTopics     = &apiError{Code: 40061, HTTP: http.StatusBadRequest, Message: "invalid request: too many topics"}
	errNoTokenProvided   = &apiError{Code: 40023, HTTP: http.StatusBadRequest, Message: "invalid request: no token provided"}
	errNotFound          = &apiError{Code: 40401, HTTP: http.StatusNotFound, Message: "page not found"}
	errJSONBodyTooLarge  = &apiError{Code: 41303, HTTP: http.StatusRequestEntityTooLarge, Message: "JSON body too large"}
	errInternal          = &apiError{Code: 50001, HTTP: http.StatusInternalServerError, Message: "internal server error"}

	// Access: ntfy answers wrong credentials with 401 and missing access
	// (including no credentials on a private topic) with 403, without a
	// WWW-Authenticate header (golden run, docs/ntfy-compat.md).
	errUnauthorized    = &apiError{Code: 40101, HTTP: http.StatusUnauthorized, Message: "unauthorized"}
	errForbidden       = &apiError{Code: 40301, HTTP: http.StatusForbidden, Message: "forbidden"}
	errUsernameInvalid = &apiError{Code: 40046, HTTP: http.StatusBadRequest, Message: "invalid request: invalid username"}
	errUserExists      = &apiError{Code: 40901, HTTP: http.StatusConflict, Message: "conflict: user already exists"}

	errTooManyRequests      = &apiError{Code: 42901, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many requests"}
	errTooManySubscriptions = &apiError{Code: 42903, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many active subscriptions"}
	errTooManyAuthFailures  = &apiError{Code: 42909, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many auth failures"}
	errTooManyNewTopics     = &apiError{Code: 42911, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many new topics, please wait"}
)

// Skirl-only codes, for answers ntfy never gives. The x90+ range keeps them
// clear of ntfy's numbering; web push (M4) uses x80+ where x90+ is full,
// setup and diagnostics (M5) x70+.
var (
	// ntfy accepts an invalid title and replaces the bad bytes with U+FFFD.
	errTitleNotUTF8 = &apiError{Code: 40090, HTTP: http.StatusBadRequest,
		Message: "invalid request: title must be valid UTF-8"}
	// The Message parameter over 4096 bytes (a body that long is an
	// attachment instead).
	errMessageTooLarge = &apiError{Code: 41390, HTTP: http.StatusRequestEntityTooLarge,
		Message: "message too large: the Message parameter is limited to 4096 bytes"}

	// Attachments (M6b), as ntfy answers them.
	errAttachmentURLInvalid = &apiError{Code: 40013, HTTP: http.StatusBadRequest, Message: "invalid request: attachment URL is invalid"}
	errAttachmentsDisabled  = &apiError{Code: 40014, HTTP: http.StatusBadRequest, Message: "invalid request: attachments not allowed"}
	errAttachmentTooLarge   = &apiError{Code: 41301, HTTP: http.StatusRequestEntityTooLarge, Message: "attachment too large, or bandwidth limit reached"}
	errBandwidthReached     = &apiError{Code: 42905, HTTP: http.StatusTooManyRequests, Message: "limit reached: daily bandwidth reached"}

	// Scheduled delivery (M6b), as ntfy answers them.
	errDelayNoCache    = &apiError{Code: 40002, HTTP: http.StatusBadRequest, Message: "cannot disable cache for delayed message"}
	errDelayParse      = &apiError{Code: 40004, HTTP: http.StatusBadRequest, Message: "invalid delay parameter: unable to parse delay"}
	errDelayTooSmall   = &apiError{Code: 40005, HTTP: http.StatusBadRequest, Message: "invalid delay parameter: too small, please refer to the docs"}
	errDelayTooLarge   = &apiError{Code: 40006, HTTP: http.StatusBadRequest, Message: "invalid delay parameter: too large, please refer to the docs"}
	errTimezoneInvalid = &apiError{Code: 40059, HTTP: http.StatusBadRequest, Message: "invalid request: invalid timezone"}

	// /api/v1.
	errPasswordInvalid     = &apiError{Code: 40091, HTTP: http.StatusBadRequest, Message: "invalid request: password must be 8 to 1024 bytes"}
	errRoleInvalid         = &apiError{Code: 40092, HTTP: http.StatusBadRequest, Message: "invalid request: role must be admin or member"}
	errNameInvalid         = &apiError{Code: 40093, HTTP: http.StatusBadRequest, Message: "invalid request: name must be at most 128 bytes of UTF-8, on one line, without control characters"}
	errRightsInvalid       = &apiError{Code: 40094, HTTP: http.StatusBadRequest, Message: "invalid request: needs read, publish or both"}
	errExpiryInvalid       = &apiError{Code: 40095, HTTP: http.StatusBadRequest, Message: "invalid request: expiry must be a length of time such as 12 hours or 30 days, at most 100 years"}
	errVisibilityInvalid   = &apiError{Code: 40096, HTTP: http.StatusBadRequest, Message: "invalid request: visibility must be private, public_read, public_write or public"}
	errRetentionInvalid    = &apiError{Code: 40097, HTTP: http.StatusBadRequest, Message: "invalid request: retention must be 1 to 3650 days"}
	errSearchTooLong       = &apiError{Code: 40098, HTTP: http.StatusBadRequest, Message: "invalid request: search is limited to 8 words and 200 bytes"}
	errParamInvalid        = &apiError{Code: 40099, HTTP: http.StatusBadRequest, Message: "invalid request: parameter invalid"}
	errPushEndpointInvalid = &apiError{Code: 40080, HTTP: http.StatusBadRequest, Message: "invalid request: push endpoint refused"}
	errPushKeysInvalid     = &apiError{Code: 40081, HTTP: http.StatusBadRequest, Message: "invalid request: push keys invalid: p256dh must be a 65-byte uncompressed P-256 point and auth 16 bytes"}
	errOriginInvalid       = &apiError{Code: 40082, HTTP: http.StatusBadRequest, Message: "invalid request: origin not allowed for notifications"}
	errTooManyDevices      = &apiError{Code: 40993, HTTP: http.StatusConflict, Message: "conflict: too many devices; a user may register 20, remove one first"}
	// SEC3 A2, DEV3: a push endpoint another person's browser registered,
	// sent with other keys (only that browser has its subscription's
	// keys); and a subscription made with a push key this server no longer
	// has (the page subscribes again with the current one).
	errSubscriptionTaken = &apiError{Code: 40984, HTTP: http.StatusConflict, Message: "conflict: this push subscription is registered by another browser"}
	errOldPushKey        = &apiError{Code: 40985, HTTP: http.StatusConflict, Message: "conflict: this push subscription was made with a push key this server no longer has; subscribe again with the current one"}
	// SEC3 DEV3: a receipt token that cannot move its device to the
	// current push key (unknown, too old, or the device has moved).
	errNothingToMove = &apiError{Code: 40475, HTTP: http.StatusNotFound, Message: "not found: nothing to move to the new push key"}
	errNotSubscribed = &apiError{Code: 40994, HTTP: http.StatusConflict, Message: "conflict: not subscribed to this topic"}
	errTooManyTests  = &apiError{Code: 42990, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many test notifications, please wait"}
	// SEC2, AUTH3: wrong passwords for one account from many places; the
	// places it signed in from before are not slowed (ratelimit.Limiter).
	errAccountSlowed = &apiError{Code: 42980, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many wrong passwords for this account, please wait"}
	errPushOff       = &apiError{Code: 50390, HTTP: http.StatusServiceUnavailable, Message: "web push is not available on this server"}
	errCrossOrigin   = &apiError{Code: 40390, HTTP: http.StatusForbidden, Message: "forbidden: cross-origin request"}
	errNoSuchThing   = &apiError{Code: 40490, HTTP: http.StatusNotFound, Message: "not found"}
	errSetupDone     = &apiError{Code: 40990, HTTP: http.StatusConflict, Message: "conflict: setup is already complete"}
	errLastAdmin     = &apiError{Code: 40991, HTTP: http.StatusConflict, Message: "conflict: the last admin cannot be deleted, demoted or disabled"}
	errTooManyTokens = &apiError{Code: 40992, HTTP: http.StatusConflict, Message: "conflict: too many tokens; a user may hold 100 that are neither revoked nor expired, revoke one first"}

	// Setup and diagnostics (M5): x70+.
	errBaseURLInvalid = &apiError{Code: 40070, HTTP: http.StatusBadRequest, Message: "invalid request: the public address must be http:// or https:// with a host, and no path, user info or query"}
	errTrustedInvalid = &apiError{Code: 40071, HTTP: http.StatusBadRequest, Message: "invalid request: trusted proxies must be addresses or CIDRs, at most 64"}
	errCheckInvalid   = &apiError{Code: 40072, HTTP: http.StatusBadRequest, Message: "invalid request: unknown check"}
	errClientInvalid  = &apiError{Code: 40073, HTTP: http.StatusBadRequest, Message: "invalid request: unknown platform or notification state"}
	errOriginRefused  = &apiError{Code: 40370, HTTP: http.StatusForbidden, Message: "forbidden: the Origin header must name this server"}
	// SEC2, AUTHZ2: the app's Delete and Cancel name one message, which
	// belongs to its sender (sequence_owner.go).
	errSequenceNotYours = &apiError{Code: 40371, HTTP: http.StatusForbidden, Message: "forbidden: only its sender, the topic's managers and admins can delete this message"}
	// SEC3, AUTH7: a token that can read, made or rotated in the web app,
	// needs the current password (native_tokens.go, confirmPassword).
	errPasswordNeeded     = &apiError{Code: 40372, HTTP: http.StatusForbidden, Message: "forbidden: a token that can read needs your current password"}
	errNoBaseURL          = &apiError{Code: 40470, HTTP: http.StatusNotFound, Message: "not found: no public address is stored yet"}
	errLocked             = &apiError{Code: 40970, HTTP: http.StatusConflict, Message: "conflict: this setting was given on the command line and cannot be changed here"}
	errConfirmPublic      = &apiError{Code: 40971, HTTP: http.StatusConflict, Message: "conflict: a trusted proxy address is public; send confirm_public to trust it"}
	errDiagnosticsRunning = &apiError{Code: 40972, HTTP: http.StatusConflict, Message: "conflict: the checks are already running"}
	errTooManyRuns        = &apiError{Code: 42970, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many diagnostic runs, please wait"}
	errAccountExpiry      = &apiError{Code: 40074, HTTP: http.StatusBadRequest, Message: "invalid request: expires must be 0 (never) or a time in the future"}

	// The admin console (M6a): x75+.
	errDefaultsInvalid  = &apiError{Code: 40075, HTTP: http.StatusBadRequest, Message: "invalid request: the default retention must be 1 to 3650 days and the visibility private, public_read, public_write or public"}
	errRateLimitInvalid = &apiError{Code: 40076, HTTP: http.StatusBadRequest, Message: "invalid request: rate limit invalid"}
	// M6b: attachment limits, the attachment expiry or the longest delay out of range.
	errQuietHoursInvalid      = &apiError{Code: 40078, HTTP: http.StatusBadRequest, Message: "invalid request: quiet hours"}
	errMessageSettingsInvalid = &apiError{Code: 40077, HTTP: http.StatusBadRequest, Message: "invalid request: sizes are bytes above 0; the attachment expiry is 1 to 87600 hours; the longest delay 1 to 720 hours"}
	errTopicExists            = &apiError{Code: 40975, HTTP: http.StatusConflict, Message: "conflict: a topic of that name exists already"}
	errRateLimitsLocked       = &apiError{Code: 40976, HTTP: http.StatusConflict, Message: "conflict: rate limits are turned off on the command line (--no-rate-limit)"}
	errTokenNotActive         = &apiError{Code: 40977, HTTP: http.StatusConflict, Message: "conflict: only an active token can be rotated"}

	// Sessions and the lock after inactivity (SEC2): 4014x, 4038x.
	errSessionLocked = &apiError{Code: 40140, HTTP: http.StatusUnauthorized, Message: "unauthorized: this session is locked; enter the password again"}
	errSharedNoPush  = &apiError{Code: 40385, HTTP: http.StatusForbidden, Message: "forbidden: notifications cannot be turned on in a sign-in on a shared computer"}
	// SEC2, what a message can do to its reader: an ntfy route asked for by
	// a picture, frame or script of a page (auth.EmbeddedLoad).
	errEmbedded = &apiError{Code: 40085, HTTP: http.StatusBadRequest,
		Message: "invalid request: a picture, frame or script on a page cannot use this address"}
)

// SEC3, who may do what: an admin's script on a topic someone else runs
// (auth.FeedsOther, AUTHZ6); a token made or rotated for someone else.
var (
	errRunByOther = &apiError{Code: 40375, HTTP: http.StatusForbidden,
		Message: "forbidden: someone else runs this topic; an admin's token or password sends there only once the admin is on its Access tab with Send, or with a token limited to it"}
	errTokenNotYours = &apiError{Code: 40376, HTTP: http.StatusForbidden,
		Message: "forbidden: a token is made and rotated only by the person it belongs to; an admin can revoke it"}
	// "HTTPS only" (DEPLOY3, headers.go): turned on only from a page Skirl
	// sees over HTTPS, at a host name the internet knows.
	errHSTSNotHTTPS = &apiError{Code: 40088, HTTP: http.StatusBadRequest,
		Message: "invalid request: HTTPS only can be turned on only from a page that Skirl sees over HTTPS"}
	errHSTSAddress = &apiError{Code: 40089, HTTP: http.StatusBadRequest,
		Message: "invalid request: browsers keep HTTPS only for a host name, not an IP address"}
	errHSTSLocalName = &apiError{Code: 40089, HTTP: http.StatusBadRequest,
		Message: "invalid request: HTTPS only is not for a name only this computer or your own network knows"}
)

// SEC2: a search waits for the person's previous one and for a free search
// slot (INPUT3); a request body that stalls or trickles is cut, and one
// that ends early is not used (INPUT4, bodyrate.go).
var (
	errSearchBusy     = &apiError{Code: 42991, HTTP: http.StatusTooManyRequests, Message: "limit reached: too many searches at once, please wait"}
	errBodyTooSlow    = &apiError{Code: 40086, HTTP: http.StatusBadRequest, Message: "invalid request: the request body arrived too slowly"}
	errBodyIncomplete = &apiError{Code: 40087, HTTP: http.StatusBadRequest, Message: "invalid request: the request body ended before its length"}
)

// writeJSON writes v as JSON with ntfy's Content-Type (no charset) and a
// trailing newline.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// limited is a 429 with the time after which the request may succeed.
type limited struct {
	*apiError
	retryAfter time.Duration
}

func (e *limited) Unwrap() error { return e.apiError }

func tooMany(e *apiError, retryAfter time.Duration) error {
	return &limited{apiError: e, retryAfter: retryAfter}
}

// statusClientGone is the status of a request whose client went away
// before it was answered (as nginx logs it): nobody reads the answer, and
// it is no server error. A browser cancels a fetch it no longer needs,
// such as a list's refetch when the list changes again (RC6).
const statusClientGone = 499

// writeError writes err as an ntfy-shaped error. Anything that is not an
// apiError is logged and reported as a 500 without detail, or, when the
// client has gone, as statusClientGone with no body. 429s carry
// Retry-After, as ntfy's do.
func writeError(w http.ResponseWriter, log *slog.Logger, r *http.Request, err error) {
	var lim *limited
	if errors.As(err, &lim) && lim.retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(lim.retryAfter.Seconds()))))
	}
	if cut := bodyCut(err); cut != nil {
		err = cut
	}
	var ae *apiError
	if !errors.As(err, &ae) {
		// A client that went away (a browser aborting a fetch it no longer
		// needs) is not a server error.
		if r.Context().Err() != nil {
			log.Debug("request ended by the client", "method", r.Method, "path", logPath(r), "err", err)
			w.WriteHeader(statusClientGone)
			return
		}
		log.Error("request failed", "method", r.Method, "path", logPath(r), "err", err)
		ae = errInternal
	}
	writeJSON(w, ae.HTTP, ae)
}
