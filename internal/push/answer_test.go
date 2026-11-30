// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// T6: what a push service said is kept as plain text the delivery log can
// show: its reason, never its markup, a control character, the
// subscription it may quote, or more than maxAnswer characters.
func TestAnswerText(t *testing.T) {
	const ep = "https://fcm.googleapis.com/fcm/send/dQw4w9WgXcQ:APA91bHPRgkF3JUikC4ENAHEeMrd41Zxv3hVZjC9KtT8OvPVGJ-hQMRKRrZuJAEcl7B338qju59zJMjw2DELjzEvxwYv7hH5Ynpc1ODQ0aT4U4OFEeco8ohsN5PjL1iC2dNtk2BAokeMCg2ZXKqpc8FXKmhX94kIxQ"
	for _, c := range []struct{ name, body, want string }{
		{"FCM's words", fcmBadUrgency, fcmBadUrgency},
		{"Apple's reason", `{"reason":"BadJwtToken"}`, "BadJwtToken"},
		{"Mozilla's", `{"code": 401, "errno": 109, "error": "Unauthorized", "message": "Request did not validate missing authorization header", "more_info": "http://autopush.readthedocs.io/en/latest/http.html#error-codes"}`,
			"Request did not validate missing authorization header Unauthorized (errno 109)"},
		{"FCM v1 style", `{"error": {"code": 400, "message": "Invalid TTL", "status": "INVALID_ARGUMENT"}}`, "Invalid TTL"},
		{"HTML page", "<html><head><title>Error 400 (Bad Request)!!1</title><style>p{color:red}</style></head><body><p>Your client has issued a <b>malformed</b> request.&nbsp;That&#39;s all we know.</p></body></html>",
			"Error 400 (Bad Request)!!1 Your client has issued a malformed request. That's all we know."},
		{"control characters", "bad\x1b[31m\nrequest\u202e here", "bad [31m request here"},
		{"the subscription quoted", "unknown registration " + ep, "unknown registration <subscription>"},
		{"its token alone", "token dQw4w9WgXcQ:APA91bHPRgkF3JUikC4ENAHEeMrd41Zxv3hVZjC9KtT8OvPVGJ-hQMRKRrZuJAEcl7B338qju59zJMjw2DELjzEvxwYv7hH5Ynpc1ODQ0aT4U4OFEeco8ohsN5PjL1iC2dNtk2BAokeMCg2ZXKqpc8FXKmhX94kIxQ is gone", "token <subscription> is gone"},
		{"nothing", "", ""},
		{"spaces only", " \n\t ", ""},
		{"invalid UTF-8", "bad \xff byte", "bad � byte"},
		{"other JSON", `{"status":"refused","code":7}`, "status: refused"},
	} {
		if got := AnswerText([]byte(c.body), ep); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	long := AnswerText([]byte(strings.Repeat("é", 1000)), ep)
	if n := utf8.RuneCountInString(long); n != maxAnswer || !strings.HasSuffix(long, "…") {
		t.Errorf("a long answer: %d characters", n)
	}
	for _, b := range []string{fcmBadUrgency, `{"reason":"BadUrgency"}`, "Invalid URGENCY"} {
		if !namesUrgency([]byte(b)) {
			t.Errorf("%q names the urgency header", b)
		}
	}
	for _, b := range []string{fcmKeyMismatch, `{"reason":"BadJwtToken"}`, ""} {
		if namesUrgency([]byte(b)) {
			t.Errorf("%q does not name the urgency header", b)
		}
	}
}
