// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"strings"

	"rsc.io/qr"
)

// qrQuiet is the white border around a QR code, in modules (the standard
// asks for four).
const qrQuiet = 4

// setupQR serves a QR code of <base_url>/install, black on white. Its text
// comes only from the stored public address, never from the request.
func (h *Handler) setupQR(w http.ResponseWriter, r *http.Request, _ caller) {
	base := h.settings.Get().BaseURL
	if base == "" {
		writeError(w, h.log, r, errNoBaseURL)
		return
	}
	svg, err := qrSVG(base + "/install")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

// qrSVG draws text as a QR code: one path, a run of black modules per
// rectangle, on a white background with the quiet zone.
func qrSVG(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	n := code.Size + 2*qrQuiet
	var p strings.Builder
	for y := range code.Size {
		for x := 0; x < code.Size; {
			if !code.Black(x, y) {
				x++
				continue
			}
			run := 1
			for code.Black(x+run, y) {
				run++
			}
			fmt.Fprintf(&p, "M%d %dh%dv1h-%dz", x+qrQuiet, y+qrQuiet, run, run)
			x += run
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`+
		`<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="%s"/></svg>`, n, n, n, n, p.String()), nil
}
