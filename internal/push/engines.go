// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// What a device's browser engine does with an update of a group's
// notification (docs/specs/RC7.md, section 1; what each does is in
// docs/help/phones.md): Chromium replaces it in place without a sound or a
// banner; Firefox replaces it but shows the banner again (without a
// sound); WebKit ignores the tag and shows every push as a new
// notification, with a banner that lights the screen, so it gets none.

// firefoxUpdateEvery is updatesEvery on Firefox, which shows the banner
// again for every replacement (it has no renotify): without a sound, but a
// banner a minute at most.
const firefoxUpdateEvery = time.Minute

// Engines, for what an update may do on a device.
const (
	engineChromium = "chromium"
	engineFirefox  = "firefox"
	engineWebKit   = "webkit"
)

// engineOf is the device's browser engine: by its push service's host,
// which only that engine's browsers use, and by its User-Agent for any
// other host (a test push service). Unknown: Chromium, which every other
// browser on Android and on a computer is.
func engineOf(d store.Device) string {
	if u, err := url.Parse(d.Endpoint); err == nil {
		host := strings.ToLower(u.Hostname())
		switch {
		case host == "fcm.googleapis.com" || host == "android.googleapis.com" || strings.HasSuffix(host, ".notify.windows.com"):
			return engineChromium
		case host == "push.services.mozilla.com" || strings.HasSuffix(host, ".push.services.mozilla.com"):
			return engineFirefox
		case strings.HasSuffix(host, ".push.apple.com"):
			return engineWebKit
		}
	}
	ua := d.UserAgent
	switch {
	case d.Platform == "iOS" || d.Platform == "iPadOS":
		return engineWebKit
	case containsAny(ua, "iPhone", "iPad", "iPod", "CriOS", "FxiOS", "EdgiOS"):
		return engineWebKit // every browser there is Safari's engine
	case strings.Contains(ua, "Firefox/"):
		return engineFirefox
	case containsAny(ua, "Chrome/", "Chromium/"):
		return engineChromium
	case strings.Contains(ua, "Safari/"):
		return engineWebKit
	}
	return engineChromium
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// updatesEvery is how often at most a group's notification is updated on
// the device; 0: never (WebKit shows every push as a new notification,
// with a banner that lights the screen).
func updatesEvery(d store.Device) time.Duration {
	switch engineOf(d) {
	case engineWebKit:
		return 0
	case engineFirefox:
		return firefoxUpdateEvery
	}
	return UpdateEvery
}

// updateTopic is the Topic header of an update (RFC 8030, section 5.4): a
// push service that honours it keeps only the newest update of the group
// for a device that is offline. Only on Mozilla's (documented, and the
// updates go there at most once a minute); not on FCM, where a topic makes
// a push the collapsible kind it throttles and delays. Letters and digits
// only, as Mozilla's service wants.
func updateTopic(d store.Device, groupSeq int64) string {
	if engineOf(d) != engineFirefox {
		return ""
	}
	if u, err := url.Parse(d.Endpoint); err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), "push.services.mozilla.com") {
		return ""
	}
	return "skirlg" + strconv.FormatInt(groupSeq, 10)
}
