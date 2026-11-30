// SPDX-License-Identifier: AGPL-3.0-only

package tz

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"io"
	"sync"
	"time"
)

// zoneinfo is Go 1.27.4's lib/time/zoneinfo.zip (IANA tz 2026c, public
// domain), the database Go's time/tzdata holds and ntfy's binary embeds.
// Every zone lookup in Skirl goes here (templates' date functions, quiet
// hours, X-Timezone) rather than to time.LoadLocation: it reads neither the
// file system nor the environment ($ZONEINFO), and gives every host the same
// answers, a bare container or Windows included.
//
//go:embed zoneinfo.zip
var zoneinfo []byte

// ErrUnknownZone is a name not in the database.
var ErrUnknownZone = errors.New("unknown time zone")

var (
	zonesOnce sync.Once
	zoneFiles map[string]*zip.File
	zonesErr  error
	zoneCache sync.Map // zone name -> *time.Location; only names in the database
)

// Load is time.LoadLocation over the embedded database: "" and "UTC"
// are UTC, "Local" is the server's zone, anything else must be a zone name
// from the database, exactly.
func Load(name string) (*time.Location, error) {
	switch name {
	case "", "UTC":
		return time.UTC, nil
	case "Local":
		return time.Local, nil
	}
	if loc, ok := zoneCache.Load(name); ok {
		return loc.(*time.Location), nil
	}
	zonesOnce.Do(func() {
		r, err := zip.NewReader(bytes.NewReader(zoneinfo), int64(len(zoneinfo)))
		if err != nil {
			zonesErr = err
			return
		}
		zoneFiles = make(map[string]*zip.File, len(r.File))
		for _, f := range r.File {
			zoneFiles[f.Name] = f
		}
	})
	if zonesErr != nil {
		return nil, zonesErr
	}
	f, ok := zoneFiles[name]
	if !ok {
		return nil, ErrUnknownZone
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocationFromTZData(name, data)
	if err != nil {
		return nil, err
	}
	actual, _ := zoneCache.LoadOrStore(name, loc)
	return actual.(*time.Location), nil
}
