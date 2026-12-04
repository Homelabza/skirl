// SPDX-License-Identifier: AGPL-3.0-only

package api

// The who-may-do-what table: every route, how the matrix calls it, and what
// each role should get (TestSEC1_AUTHZ_Matrix). Expectations follow
// principle, and the product's stated intent where that is sound:
//
//   - reading a topic's messages (streams, the inbox, one message, its
//     scheduled messages) needs read; sending needs publish; someone who
//     may only send sees, of the scheduled messages, only their own (SEC2,
//     AUTHZ1);
//   - a sequence belongs to its sender (SEC2, AUTHZ2): updating, clearing
//     or deleting it, deleting a message in the app or cancelling a
//     scheduled one is for its sender, the topic's managers and admins.
//     The world's messages were sent with the admin's token, so only the
//     admin, that token and mgr on granted may; anyone else who may send
//     gets a sequence of their own on the ntfy routes (200, counted as
//     refused: azSameSequence) and 403 in the app;
//   - tokens are for scripts: /api/v1 routes that change state need a session
//     (native.go), and token routes of the ntfy account API need a password;
//   - running a topic (access, settings, capture, delete) is for admins and
//     its creator; objects by id (tokens, devices, deliveries) for their owner
//     and, where an admin page needs it, admins.

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
)

var (
	azTopics3   = []string{"pub", "priv", "granted"}
	azTopicsNew = []string{"pub", "priv", "granted", "new"}
	azTopicsSub = []string{"pub", "priv", "granted", "new", "pub+priv"}
	azTopicsOpt = []string{"-", "pub", "priv", "granted"}
)

var (
	exAll     = func(string, string) azVerdict { return azAllow }
	exNone    = func(string, string) azVerdict { return azDeny }
	exPublish = azIf(azPublish)
	exRead    = azIf(azRead)
	// A sequence of the world's (the admin's token's): its sender, the
	// topic's managers and admins; on "new", whoever makes the topic.
	exSequence = azIf(func(r, t string) bool {
		if t == "new" {
			return azCanCreate(r)
		}
		return azPublish(r, t) && azActsForAdmin(r, t)
	})
	exLive         = azIf(func(r, _ string) bool { return r != "anon" })
	exSession      = azIf(func(r, _ string) bool { return azIsSession(r) })
	exUnrestricted = azIf(func(r, _ string) bool { return azIsSession(r) || r == "tok-full" || r == "admin-token" })
	exAdminAny     = azIf(func(r, _ string) bool { return azAdminAny(r) })
	exAdmin        = azIf(func(r, _ string) bool { return r == "admin" })
	exManage       = azIf(azManage)
	exSRead        = azIf(func(r, t string) bool { return azIsSession(r) && azRead(r, t) })
	exSPublish     = azIf(func(r, t string) bool { return azIsSession(r) && azPublish(r, t) })
	// Deleting a message, or cancelling a scheduled one, in the app.
	exSDelete = azIf(func(r, t string) bool {
		return azIsSession(r) && azRead(r, t) && azPublish(r, t) && azActsForAdmin(r, t)
	})
	exSReadOpt = azIf(func(r, t string) bool { return azIsSession(r) && (t == "-" || azRead(r, t)) })
	exUsable   = azIf(func(r, t string) bool { return r != "anon" && t != "new" && (azRead(r, t) || azPublish(r, t)) })
	// The scheduled list shows the messages' text: read is needed to see it.
	exScheduled   = azIf(func(r, t string) bool { return r != "anon" && azRead(r, t) && azPublish(r, t) })
	exTokenCreate = azIf(func(r, t string) bool {
		return azIsSession(r) && (t == "-" || r == "admin" || azRead(r, t) || azPublish(r, t))
	})
	exGinaOrAdmin = azIf(func(r, _ string) bool { return r == "member-granted" || r == "admin" })
	// A file: whoever may read its topic; on pub (anyone may read) anyone.
	exFile = azIf(func(r, t string) bool { return t == "pub" || azRead(r, t) })
	exGina = azIf(func(r, _ string) bool { return r == "member-granted" })
)

// azActsForAdmin: may act on what the admin's token sent to t (admins and
// that token; the topic's maker, mgr, on granted).
func azActsForAdmin(r, t string) bool { return azAdminAny(r) || r == "manager" && t == "granted" }

// azSameSequence: allowed means the answer is about the sequence asked for
// ({SID}), not a sequence of the caller's own.
func azSameSequence(_ *azWorld, topic string, rec *httptest.ResponseRecorder) bool {
	var m struct {
		SequenceID string `json:"sequence_id"`
	}
	return rec.Code == 200 && json.Unmarshal(rec.Body.Bytes(), &m) == nil && m.SequenceID == "seq-"+topic
}

func azR(pattern, path, body string, kind azKind, topics []string, exp azExp) azRoute {
	method, _, _ := strings.Cut(pattern, " ")
	return azRoute{pattern: pattern, method: method, path: path, body: body, kind: kind, topics: topics, expect: exp}
}

func (rt azRoute) withHdr(k, v string) azRoute {
	h := map[string]string{k: v}
	for a, b := range rt.hdr {
		h[a] = b
	}
	rt.hdr = h
	return rt
}

func (rt azRoute) streaming() azRoute { rt.stream = true; return rt }

// sequence: one of the update, clear and delete routes (azSameSequence).
func (rt azRoute) sequence() azRoute { rt.ok, rt.ownOnly = azSameSequence, true; return rt }
func (rt azRoute) changes() azRoute  { rt.mutates = true; return rt }
func (rt azRoute) okIf(f func(*azWorld, string, *httptest.ResponseRecorder) bool) azRoute {
	rt.ok = f
	return rt
}

// ownsOnly: a 2xx that okIf does not count as allowed showed only what the
// role sent itself (the table's "own").
func (rt azRoute) ownsOnly() azRoute { rt.ownOnly = true; return rt }

func azErrCode(code int, apiCode string) func(*azWorld, string, *httptest.ResponseRecorder) bool {
	return func(_ *azWorld, _ string, rec *httptest.ResponseRecorder) bool {
		return rec.Code == code && strings.Contains(rec.Body.String(), apiCode)
	}
}

func azFallback(pattern, path string, topics []string, exp azExp) azRoute {
	rt := azR(pattern, path, "", azNone, topics, exp)
	rt.fallback = true
	return rt
}

func azRoutes() []azRoute {
	device := `{"endpoint":"{FAKE}/push/{ROLE}","keys":{"p256dh":"{P256}","auth":"{AUTH}"},"label":"x","platform":"macOS","installed":false}`
	receipt := "/api/v1/receipts/AAAAAAAAAAAAAAAAAAAAAA"
	rs := []azRoute{
		// ntfy-compatible routes (api.go, Register).
		azR("GET /v1/health", "/v1/health", "", azNone, nil, exAll),
		azR("PUT /{$}", "/", `{"topic":"{T}","message":"m"}`, azNtfy, azTopicsNew, exPublish),
		azR("POST /{$}", "/", `{"topic":"{T}","message":"m"}`, azNtfy, azTopicsNew, exPublish),
		azR("PUT /{topic}", "/{T}", "m", azNtfy, azTopicsNew, exPublish),
		azR("POST /{topic}", "/{T}", "m", azNtfy, azTopicsNew, exPublish),
		azR("GET /{topic}/publish", "/{T}/publish?message=m", "", azNtfy, azTopicsNew, exPublish).changes(),
		azR("GET /{topic}/send", "/{T}/send?message=m", "", azNtfy, azTopicsNew, exPublish).changes(),
		azR("GET /{topic}/trigger", "/{T}/trigger?message=m", "", azNtfy, azTopicsNew, exPublish).changes(),
		azR("GET /{topics}/json", "/{T}/json?poll=1", "", azNtfy, azTopicsSub, exRead),
		azR("GET /{topics}/sse", "/{T}/sse?poll=1", "", azNtfy, azTopicsSub, exRead),
		azR("GET /{topics}/raw", "/{T}/raw?poll=1", "", azNtfy, azTopicsSub, exRead),
		// Without an upgrade the handler answers 40016 once access is decided.
		azR("GET /{topics}/ws", "/{T}/ws", "", azNtfy, azTopicsSub, exRead).okIf(azErrCode(400, "40016")),
		// A 200 for a sequence of the caller's own is refused (azSameSequence).
		azR("POST /{topic}/{sid}", "/{T}/{SID}", "updated", azNtfy, azTopicsNew, exSequence).sequence(),
		azR("PUT /{topic}/{sid}", "/{T}/{SID}", "updated", azNtfy, azTopicsNew, exSequence).sequence(),
		azR("DELETE /{topic}/{sid}", "/{T}/{SID}", "", azNtfy, azTopicsNew, exSequence).sequence(),
		azR("PUT /{topic}/{sid}/clear", "/{T}/{SID}/clear", "", azNtfy, azTopicsNew, exSequence).sequence(),
		azR("GET /{topic}/{sid}/clear", "/{T}/{SID}/clear", "", azNtfy, azTopicsNew, exSequence).sequence().changes(),
		azR("PUT /{topic}/{sid}/read", "/{T}/{SID}/read", "", azNtfy, azTopicsNew, exSequence).sequence(),
		azR("GET /{topic}/{sid}/read", "/{T}/{SID}/read", "", azNtfy, azTopicsNew, exSequence).sequence().changes(),
		azR("GET /{topic}/{sid}/delete", "/{T}/{SID}/delete", "", azNtfy, azTopicsNew, exSequence).sequence().changes(),
		// Anyone gets an answer; anonymous callers ntfy's "*" entry.
		azR("GET /v1/account", "/v1/account", "", azNtfy, nil, exAll),
		azR("POST /v1/account/token", "/v1/account/token", "", azNtfy, nil, exSession),
		azR("PATCH /v1/account/token", "/v1/account/token", `{"token":"{OWN}","label":"renamed"}`, azNtfy, nil, exSession),
		azR("DELETE /v1/account/token", "/v1/account/token", "", azNtfy, nil, exUnrestricted).withHdr("X-Token", "{OWN}"),
		azR("GET /v1/version", "/v1/version", "", azNtfy, nil, exAdminAny),
		azR("GET /{topics}/auth", "/{T}/auth", "", azNtfy, azTopicsSub, exRead),
		azR("OPTIONS /", "/pub/json", "", azNone, nil, exAll),
		azR("GET /{topic}", "/{T}", "", azNone, azTopicsNew, exNone),
		// What Fallback serves.
		// A file goes to whoever may read its topic now; on a topic anyone
		// may read, to anyone with the link (SEC3 AUTHZ7, file_access.go).
		azFallback("GET /file/{id} (Fallback)", "{FILE}", azTopics3, exFile),
		azFallback("GET /api/... unknown (Fallback)", "/api/v1/nothing-here", nil, exNone),
		azFallback("GET /v1/... unknown (Fallback)", "/v1/nothing-here", nil, exNone),

		// /api/v1 (native.go, registerNative).
		azR("GET /api/v1/setup/state", "/api/v1/setup/state", "", azNativePublic, nil, exAll),
		azR("POST /api/v1/setup/admin", "/api/v1/setup/admin", `{"username":"late","password":"late-password"}`, azNativePublic, nil, exNone),
		azR("GET /api/v1/setup/probe", "/api/v1/setup/probe", "", azNative, nil, exAdmin),
		azR("GET /api/v1/setup/sse", "/api/v1/setup/sse", "", azNative, nil, exAdmin).streaming(),
		azR("GET /api/v1/setup/ws", "/api/v1/setup/ws", "", azNative, nil, exAdmin).withHdr("Origin", "http://example.com").okIf(azErrCode(426, "")),
		azR("PUT /api/v1/setup/address", "/api/v1/setup/address", `{"base_url":"https://other.test"}`, azNative, nil, exAdmin),
		azR("PUT /api/v1/setup/proxy", "/api/v1/setup/proxy", `{"enabled":false,"trusted":[]}`, azNative, nil, exAdmin),
		azR("POST /api/v1/setup/skip", "/api/v1/setup/skip", `{"check":"https"}`, azNative, nil, exAdmin),
		azR("POST /api/v1/setup/complete", "/api/v1/setup/complete", "", azNative, nil, exAdmin),
		azR("GET /api/v1/setup/qr.svg", "/api/v1/setup/qr.svg", "", azNative, nil, exAdmin),

		azR("POST /api/v1/auth/login", "/api/v1/auth/login", `{"username":"gina","password":"gina-password"}`, azNativePublic, nil, exAll),
		azR("POST /api/v1/auth/logout", "/api/v1/auth/logout", "", azNativePublic, nil, exAll),
		azR("GET /api/v1/auth/me", "/api/v1/auth/me", "", azNative, nil, exLive),
		azR("POST /api/v1/auth/password", "/api/v1/auth/password", `{"current":"{PW}","new":"another-password-1"}`, azNative, nil, exSession),
		// SEC2: the lock after inactivity and the sessions lists. A person's
		// own route never reaches someone else's session (the victim's);
		// only an admin's route ends another person's.
		azR("POST /api/v1/auth/activity", "/api/v1/auth/activity", "", azNative, nil, exSession),
		azR("POST /api/v1/auth/unlock", "/api/v1/auth/unlock", `{"password":"{PW}"}`, azNativePublic, nil, exSession),
		azR("GET /api/v1/auth/sessions", "/api/v1/auth/sessions", "", azNative, nil, exSession),
		azR("DELETE /api/v1/auth/sessions/{id}", "/api/v1/auth/sessions/{VSESSION}", "", azNative, nil, exNone),
		azR("PUT /api/v1/auth/lock", "/api/v1/auth/lock", `{"lock_after":900}`, azNative, nil, exSession),

		azR("GET /api/v1/users", "/api/v1/users", "", azNative, nil, exAdmin),
		azR("POST /api/v1/users", "/api/v1/users", `{"username":"newbie","password":"newbie-password"}`, azNative, nil, exAdmin),
		azR("GET /api/v1/users/{id}", "/api/v1/users/{GINA}", "", azNative, nil, exAdmin),
		azR("PATCH /api/v1/users/{id}", "/api/v1/users/{GINA}", `{"display_name":"G"}`, azNative, nil, exAdmin),
		azR("DELETE /api/v1/users/{id}", "/api/v1/users/{VICTIM}", "", azNative, nil, exAdmin),
		azR("POST /api/v1/users/{id}/sessions/revoke", "/api/v1/users/{VICTIM}/sessions/revoke", "", azNative, nil, exAdmin),
		azR("GET /api/v1/users/{id}/sessions", "/api/v1/users/{VICTIM}/sessions", "", azNative, nil, exAdmin),
		azR("DELETE /api/v1/users/{id}/sessions/{sid}", "/api/v1/users/{VICTIM}/sessions/{VSESSION}", "", azNative, nil, exAdmin),

		azR("GET /api/v1/topics", "/api/v1/topics", "", azNative, nil, exLive),
		azR("POST /api/v1/topics", "/api/v1/topics", `{"name":"fresh"}`, azNative, nil, exSession),
		azR("GET /api/v1/topics/{name}", "/api/v1/topics/{T}", "", azNative, azTopicsNew, exUsable),
		azR("PATCH /api/v1/topics/{name}", "/api/v1/topics/{T}", `{"display_name":"x"}`, azNative, azTopics3, exManage),
		azR("DELETE /api/v1/topics/{name}", "/api/v1/topics/{T}", "", azNative, azTopics3, exManage),
		azR("GET /api/v1/topics/{name}/access", "/api/v1/topics/{T}/access", "", azNative, azTopics3, exManage),
		// Allowed means the text of what the admin's token scheduled came back.
		azR("GET /api/v1/topics/{name}/scheduled", "/api/v1/topics/{T}/scheduled", "", azNative, azTopics3, exScheduled).
			okIf(func(_ *azWorld, topic string, rec *httptest.ResponseRecorder) bool {
				return rec.Code == 200 && strings.Contains(rec.Body.String(), `"later `+topic+`"`)
			}).ownsOnly(),
		azR("DELETE /api/v1/topics/{name}/scheduled/{id}", "/api/v1/topics/{T}/scheduled/{SCHED}", "", azNative, azTopics3, exSDelete),
		azR("PUT /api/v1/topics/{name}/access/{username}", "/api/v1/topics/{T}/access/nora", `{"can_read":true}`, azNative, azTopics3, exManage),
		azR("DELETE /api/v1/topics/{name}/access/{username}", "/api/v1/topics/{T}/access/victim", "", azNative, azTopics3, exManage),
		azR("PUT /api/v1/topics/{name}/subscription", "/api/v1/topics/{T}/subscription", "", azNative, azTopics3, exSRead),
		azR("DELETE /api/v1/topics/{name}/subscription", "/api/v1/topics/{T}/subscription", "", azNative, azTopics3, exSRead),

		azR("GET /api/v1/tokens", "/api/v1/tokens", "", azNative, nil, exSession),
		azR("POST /api/v1/tokens", "/api/v1/tokens", `{"name":"n","topic":"{TT}","can_publish":true}`, azNative, azTopicsOpt, exTokenCreate),
		azR("PATCH /api/v1/tokens/{id}", "/api/v1/tokens/{GTOK}", `{"name":"renamed"}`, azNative, nil, exGinaOrAdmin),
		azR("DELETE /api/v1/tokens/{id}", "/api/v1/tokens/{GTOK}", "", azNative, nil, exGinaOrAdmin),
		// The new secret goes only to the token's owner (SEC3): admins revoke.
		// The target can read: rotating it needs the password (SEC3, AUTH7).
		azR("POST /api/v1/tokens/{id}/rotate", "/api/v1/tokens/{GTOK}/rotate", `{"password":"{PW}"}`, azNative, nil, exGina),
		azR("GET /api/v1/admin/tokens", "/api/v1/admin/tokens", "", azNative, nil, exAdmin),
		azR("DELETE /api/v1/admin/tokens/{id}", "/api/v1/admin/tokens/{GTOK}", "", azNative, nil, exAdmin),

		azR("GET /api/v1/messages", "/api/v1/messages{TQ}", "", azNative, azTopicsOpt, exSReadOpt),
		azR("POST /api/v1/messages", "/api/v1/messages", `{"topic":"{T}","message":"hi"}`, azNative, azTopicsNew, exSPublish),
		azR("POST /api/v1/messages/read-all", "/api/v1/messages/read-all", `{"topic":"{TT}","through":1}`, azNative, azTopicsOpt, exSReadOpt),
		azR("GET /api/v1/messages/{id}", "/api/v1/messages/{MSG}", "", azNative, azTopics3, exSRead),
		azR("GET /api/v1/messages/{id}/versions", "/api/v1/messages/{MSG}/versions", "", azNative, azTopics3, exSRead),
		azR("POST /api/v1/messages/{id}/read", "/api/v1/messages/{MSG}/read", "", azNative, azTopics3, exSRead),
		azR("POST /api/v1/messages/{id}/unread", "/api/v1/messages/{MSG}/unread", "", azNative, azTopics3, exSRead),
		azR("GET /api/v1/messages/{id}/group", "/api/v1/messages/{MSG}/group", "", azNative, azTopics3, exSRead),
		azR("POST /api/v1/messages/{id}/group/read", "/api/v1/messages/{MSG}/group/read", "", azNative, azTopics3, exSRead),
		azR("POST /api/v1/messages/{id}/group/unread", "/api/v1/messages/{MSG}/group/unread", "", azNative, azTopics3, exSRead),
		azR("DELETE /api/v1/messages/{id}", "/api/v1/messages/{MSG}", "", azNative, azTopics3, exSDelete),
		// Allowed here means the id came back: it is only for those who may read.
		azR("POST /api/v1/messages/existing", "/api/v1/messages/existing", `{"ids":["{MSG}"]}`, azNative, azTopics3, exSRead).
			okIf(func(w *azWorld, topic string, rec *httptest.ResponseRecorder) bool {
				return rec.Code == 200 && strings.Contains(rec.Body.String(), w.msg[topic])
			}),
		// A message's file, for the app (SEC3 AUTHZ7): who may read its topic now.
		azR("GET /api/v1/files/{file}", "/api/v1/files/{NFILE}", "", azNative, azTopics3, exSRead),

		azR("GET /api/v1/events", "/api/v1/events", "", azNative, nil, exSession).streaming(),

		azR("GET /api/v1/push/key", "/api/v1/push/key", "", azNative, nil, exSession),
		azR("GET /api/v1/push/quiet-hours", "/api/v1/push/quiet-hours", "", azNative, nil, exSession),
		azR("PUT /api/v1/push/quiet-hours", "/api/v1/push/quiet-hours",
			`{"enabled":false,"from":"22:00","to":"07:00","days":[],"timezone":"","min_priority":5}`, azNative, nil, exSession),
		azR("GET /api/v1/devices", "/api/v1/devices", "", azNative, nil, exSession),
		azR("POST /api/v1/devices", "http://localhost:8080/api/v1/devices", device, azNative, nil, exSession).withHdr("Origin", "http://localhost:8080"),
		azR("PATCH /api/v1/devices/{id}", "/api/v1/devices/{GDEV}", `{"label":"y"}`, azNative, nil, exGina),
		azR("DELETE /api/v1/devices/{id}", "/api/v1/devices/{GDEV}", "", azNative, nil, exGina),
		azR("POST /api/v1/devices/{id}/test", "/api/v1/devices/{GDEV}/test", "", azNative, nil, exGina),
		azR("GET /api/v1/messages/{id}/deliveries", "/api/v1/messages/{MSG}/deliveries", "", azNative, azTopics3, exSRead),
		azR("GET /api/v1/deliveries/{id}", "/api/v1/deliveries/{GDEL}", "", azNative, nil, exGinaOrAdmin),
		azR("PATCH /api/v1/topics/{name}/subscription", "/api/v1/topics/{T}/subscription", `{"min_priority":2}`, azNative, azTopics3, exSRead),
		azR("GET /api/v1/topics/{name}/capture", "/api/v1/topics/{T}/capture", "", azNative, azTopics3, exManage),
		azR("POST /api/v1/topics/{name}/capture", "/api/v1/topics/{T}/capture", "", azNative, azTopics3, exManage),
		azR("DELETE /api/v1/topics/{name}/capture", "/api/v1/topics/{T}/capture", "", azNative, azTopics3, exManage),
		azR("POST /api/v1/topics/{name}/capture/preview", "/api/v1/topics/{T}/capture/preview", `{"message":"hi","body":{}}`, azNative, azTopics3, exManage),
		azR("POST /api/v1/receipts/{token}", receipt, "", azNativePublic, nil, exAll),
		azR("POST /api/v1/receipts/{token}/failure", receipt+"/failure", `{"step":"show","error":"x"}`, azNativePublic, nil, exAll),
		// RC7: a repeats group's notification closed; the same answer for any token.
		azR("POST /api/v1/receipts/{token}/closed", receipt+"/closed", "", azNativePublic, nil, exAll),
		// SEC3 DEV3: only the token of a push to a device that has to move
		// moves it; this one is no such token, for anyone.
		azR("POST /api/v1/receipts/{token}/key", receipt+"/key", "", azNativePublic, nil, exNone),
		azR("POST /api/v1/receipts/{token}/move", receipt+"/move", `{"endpoint":"https://fcm.googleapis.com/fcm/send/x","keys":{"p256dh":"x","auth":"y"}}`, azNativePublic, nil, exNone),
		azR("POST /api/v1/admin/push/rotate-key", "/api/v1/admin/push/rotate-key", "", azNative, nil, exAdmin),

		azR("POST /api/v1/clients/seen", "/api/v1/clients/seen", `{"platform":"Chrome on macOS","installed":false,"push":"on"}`, azNative, nil, exSession),
		azR("POST /api/v1/admin/diagnostics/run", "/api/v1/admin/diagnostics/run", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/diagnostics", "/api/v1/admin/diagnostics", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/devices", "/api/v1/admin/devices", "", azNative, nil, exAdmin),
		azR("POST /api/v1/admin/devices/{id}/test", "/api/v1/admin/devices/{GDEV}/test", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/deliveries/recent", "/api/v1/admin/deliveries/recent", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/deliveries", "/api/v1/admin/deliveries", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/overview", "/api/v1/admin/overview", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/topics", "/api/v1/admin/topics", "", azNative, nil, exAdmin),
		azR("GET /api/v1/templates", "/api/v1/templates", "", azNative, nil, exLive),
		azR("GET /api/v1/admin/templates", "/api/v1/admin/templates", "", azNative, nil, exAdmin),
		azR("POST /api/v1/admin/templates/preview", "/api/v1/admin/templates/preview", `{"message":"hi","body":{}}`, azNative, nil, exAdmin),
		azR("PUT /api/v1/admin/templates/{name}", "/api/v1/admin/templates/newtpl", `{"message":"hi"}`, azNative, nil, exAdmin),
		azR("DELETE /api/v1/admin/templates/{name}", "/api/v1/admin/templates/mytpl", "", azNative, nil, exAdmin),
		azR("POST /api/v1/admin/templates/renamed/dismiss", "/api/v1/admin/templates/renamed/dismiss", "", azNative, nil, exAdmin),
		azR("GET /api/v1/admin/settings", "/api/v1/admin/settings", "", azNative, nil, exAdmin),
		azR("PATCH /api/v1/admin/settings", "/api/v1/admin/settings", `{}`, azNative, nil, exAdmin),
		azR("OPTIONS /api/", "/api/v1/topics", "", azNone, nil, exNone),
	}
	return rs
}
