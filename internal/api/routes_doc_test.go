// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
)

var updateAPIDoc = flag.Bool("update-docs", false, "rewrite the route table in docs/api.md")

// routeSummaries says what each /api/v1 route does, for docs/api.md. A
// route added without one fails TestAPIReference.
var routeSummaries = map[string]string{
	"GET /api/v1/setup/state":                        "Whether an admin exists, a setup token is needed, and setup is finished",
	"POST /api/v1/setup/admin":                       "Create the first admin with the setup token (X-Setup-Token), only while nobody has ever had an account; signs them in",
	"GET /api/v1/setup/probe":                        "What the server sees of this request (address, scheme, forwarded headers), for the connection test",
	"GET /api/v1/setup/sse":                          "A test event stream, for the connection test",
	"GET /api/v1/setup/ws":                           "A test WebSocket, for the connection test",
	"PUT /api/v1/setup/address":                      "Store the public address",
	"PUT /api/v1/setup/proxy":                        "Turn reverse-proxy mode on or off and set the trusted proxies",
	"POST /api/v1/setup/skip":                        "Record a check the admin continues without",
	"POST /api/v1/setup/complete":                    "Mark setup as finished",
	"GET /api/v1/setup/qr.svg":                       "A QR code of the public address, to open on a phone",
	"POST /api/v1/auth/login":                        "Sign in with a user name and password; sets the session cookie",
	"POST /api/v1/auth/logout":                       "Sign out; clears the session cookie",
	"GET /api/v1/auth/me":                            "The signed-in user",
	"POST /api/v1/auth/password":                     "Change your password (the current one is required); other sessions end, and the answer lists the tokens made before it",
	"POST /api/v1/auth/activity":                     "The person used the app: the lock counts from now (sent by the app, at most once a minute while in use)",
	"POST /api/v1/auth/unlock":                       "Enter the password again to unlock this browser's locked session",
	"GET /api/v1/auth/sessions":                      "Your sessions: where each was made, when used, when it ends",
	"DELETE /api/v1/auth/sessions/{id}":              "End one of your sessions, with the devices it set up",
	"PUT /api/v1/auth/lock":                          "Your own \"Lock after\", shorter than the server's",
	"GET /api/v1/users":                              "List people",
	"POST /api/v1/users":                             "Add a person",
	"GET /api/v1/users/{id}":                         "One person",
	"PATCH /api/v1/users/{id}":                       "Change a person: display name, role, password, may create topics, disabled",
	"DELETE /api/v1/users/{id}":                      "Delete a person, with their tokens, sessions and devices",
	"POST /api/v1/users/{id}/sessions/revoke":        "Sign a person out everywhere",
	"GET /api/v1/users/{id}/sessions":                "A person's sessions",
	"DELETE /api/v1/users/{id}/sessions/{sid}":       "End one of a person's sessions, with the devices it set up",
	"GET /api/v1/topics":                             "The topics you may read or publish to, with your access",
	"POST /api/v1/topics":                            "Create a topic",
	"GET /api/v1/topics/{name}":                      "One topic",
	"PATCH /api/v1/topics/{name}":                    "Change a topic: display name, visibility, retention",
	"DELETE /api/v1/topics/{name}":                   "Delete a topic and its messages",
	"GET /api/v1/topics/{name}/access":               "Who may read and publish to a topic",
	"GET /api/v1/topics/{name}/scheduled":            "Messages waiting for their time: every one for those who may read the topic, else the caller's own",
	"DELETE /api/v1/topics/{name}/scheduled/{id}":    "Cancel a scheduled message: its sender, the topic's managers, admins",
	"PUT /api/v1/topics/{name}/access/{username}":    "Give a person access to a topic",
	"DELETE /api/v1/topics/{name}/access/{username}": "Take a person's access away",
	"PUT /api/v1/topics/{name}/subscription":         "Put a topic in your inbox",
	"DELETE /api/v1/topics/{name}/subscription":      "Take a topic out of your inbox",
	"PATCH /api/v1/topics/{name}/subscription":       "Mute a topic, or notify only from a priority",
	"GET /api/v1/topics/{name}/capture":              "What the topic caught while listening for a real message (its managers)",
	"POST /api/v1/topics/{name}/capture":             "Listen for a real message for 15 minutes",
	"DELETE /api/v1/topics/{name}/capture":           "Stop listening and forget what was caught",
	"POST /api/v1/topics/{name}/capture/preview":     "A template rendered against a body, for the topic's managers",
	"GET /api/v1/tokens":                             "Your tokens (masked)",
	"POST /api/v1/tokens":                            "Create a token; the secret is in this answer only",
	"PATCH /api/v1/tokens/{id}":                      "Rename a token",
	"DELETE /api/v1/tokens/{id}":                     "Revoke a token",
	"POST /api/v1/tokens/{id}/rotate":                "Replace a token's secret; the new one is in this answer only",
	"GET /api/v1/admin/tokens":                       "Everyone's tokens (masked)",
	"DELETE /api/v1/admin/tokens/{id}":               "Revoke anyone's token",
	"GET /api/v1/messages":                           "Your inbox: messages of your subscribed topics, newest first, with filters and a cursor",
	"POST /api/v1/messages":                          "Publish from the web app",
	"POST /api/v1/messages/read-all":                 "Mark everything read, in one topic or in all of yours",
	"GET /api/v1/messages/{id}":                      "One message",
	"GET /api/v1/messages/{id}/versions":             "The earlier versions of a message that was updated",
	"POST /api/v1/messages/{id}/read":                "Mark a message read",
	"POST /api/v1/messages/{id}/unread":              "Mark a message unread",
	"DELETE /api/v1/messages/{id}":                   "Delete a message, every version, for everyone: as DELETE /{topic}/{sequence id}, for its sender, the topic's managers and admins",
	"POST /api/v1/messages/existing":                 "Which of the given message ids (at most 100) are still there for you: the app closes the notifications of the others",
	"GET /api/v1/files/{file}":                       "A message's file, if you may read its topic now",
	"GET /api/v1/messages/{id}/group":                "Every message of a message's group of repeats, newest first, with a cursor (the message alone if it is in none)",
	"POST /api/v1/messages/{id}/group/read":          "Mark every message of a message's group of repeats read",
	"POST /api/v1/messages/{id}/group/unread":        "Mark every message of a message's group of repeats unread",
	"GET /api/v1/messages/{id}/deliveries":           "Which of your devices got a message, and when or why not",
	"GET /api/v1/events":                             "A server-sent event stream of your inbox: new messages, read state, updates and deletions",
	"GET /api/v1/push/key":                           "The server's web push (VAPID) public key",
	"GET /api/v1/push/quiet-hours":                   "Your quiet hours",
	"PUT /api/v1/push/quiet-hours":                   "Set your quiet hours",
	"GET /api/v1/devices":                            "Your devices",
	"POST /api/v1/devices":                           "Register this browser's push subscription",
	"PATCH /api/v1/devices/{id}":                     "Rename a device",
	"DELETE /api/v1/devices/{id}":                    "Remove a device",
	"POST /api/v1/devices/{id}/test":                 "Send a test notification to a device",
	"POST /api/v1/receipts/{token}":                  "A device confirms a push arrived (the one-time token comes inside the push); the body may name its service worker's build",
	"POST /api/v1/receipts/{token}/failure":          "A device's service worker reports a step of its push handler that failed: the step, the error's name and a short message",
	"POST /api/v1/receipts/{token}/closed":           "A device's service worker reports that the person closed a repeats group's notification: no more of the group goes to that device until it ends",
	"POST /api/v1/receipts/{token}/key":              "After the push keys were replaced, a device's service worker asks for the new public key, with the token of a push that asked it to move",
	"POST /api/v1/receipts/{token}/move":             "A device's service worker sends its new subscription, made with the new push key, with the same token: the same device, its history kept",
	"POST /api/v1/admin/push/rotate-key":             "Replace the push key pair (after a leak of the database or a backup); devices move to the new one with their next notification",
	"GET /api/v1/deliveries/{id}":                    "One delivery, for its device's owner or an admin",
	"POST /api/v1/clients/seen":                      "This browser reports its platform and push state, for Diagnostics",
	"POST /api/v1/admin/diagnostics/run":             "Run the diagnostics now",
	"GET /api/v1/admin/diagnostics":                  "The last diagnostics run",
	"GET /api/v1/admin/devices":                      "Every device, with its state",
	"POST /api/v1/admin/devices/{id}/test":           "Send a test notification to anyone's device",
	"GET /api/v1/admin/deliveries/recent":            "The latest deliveries, for the overview",
	"GET /api/v1/admin/deliveries":                   "The delivery log, with filters",
	"GET /api/v1/admin/overview":                     "Counts and problems for the admin overview, and how many people are signed in",
	"GET /api/v1/admin/topics":                       "Every topic, with message and subscriber counts",
	"GET /api/v1/templates":                          "Template names and their events, for \"Send to this topic\"",
	"GET /api/v1/admin/templates":                    "Every template, built-in and custom, with its parts, and those the upgrade renamed",
	"POST /api/v1/admin/templates/renamed/dismiss":   "Take the note of the templates the upgrade renamed away, for every admin",
	"POST /api/v1/admin/templates/preview":           "Render a template against a sample (30 a minute)",
	"PUT /api/v1/admin/templates/{name}":             "Create or replace a custom template",
	"DELETE /api/v1/admin/templates/{name}":          "Delete a custom template (a built-in of that name comes back)",
	"GET /api/v1/admin/settings":                     "The server's settings",
	"PATCH /api/v1/admin/settings":                   "Change settings",
}

var who = map[access]string{
	public:       "anyone",
	signedIn:     "signed in (session or token)",
	sessionOnly:  "session",
	sessionAdmin: "admin session",
}

const apiDoc = "../../docs/api.md"

// docs/api.md lists every /api/v1 route as the code registers it, with who
// may call it (docs/specs/R1.md, section 6). After adding a route, give it
// a summary above, then:
// go test ./internal/api -run TestAPIReference -args -update-docs
func TestAPIReference(t *testing.T) {
	hs := newHarness(t)
	routes := hs.h.nativeRoutes
	if len(routes) < 50 {
		t.Fatalf("only %d routes recorded", len(routes))
	}
	seen := map[string]bool{}
	var b strings.Builder
	b.WriteString("| Method | Path | Who | |\n|---|---|---|---|\n")
	for _, r := range routes {
		seen[r.pattern] = true
		sum, ok := routeSummaries[r.pattern]
		if !ok {
			t.Errorf("%s has no summary in routes_doc_test.go", r.pattern)
		}
		method, path, _ := strings.Cut(r.pattern, " ")
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", method, path, who[r.need], sum)
	}
	for p := range routeSummaries {
		if !seen[p] {
			t.Errorf("routes_doc_test.go describes %s, which is not registered", p)
		}
	}
	want := b.String()
	raw, err := os.ReadFile(apiDoc)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	begin, end := "<!-- generated:routes -->\n", "<!-- end:routes -->"
	i, j := strings.Index(doc, begin), strings.Index(doc, end)
	if i < 0 || j < i {
		t.Fatalf("%s has no routes block", apiDoc)
	}
	if doc[i+len(begin):j] == want {
		return
	}
	if *updateAPIDoc {
		if err := os.WriteFile(apiDoc, []byte(doc[:i+len(begin)]+want+doc[j:]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Errorf("docs/api.md's route table differs from the routes; run: go test ./internal/api -run TestAPIReference -args -update-docs")
}
