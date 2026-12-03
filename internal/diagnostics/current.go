// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"sync"
)

// What Diagnostics, Overview and the Admin count show is the state now
// (RC1, the owner's review of PR #31). They used to show the stored run as
// it was when it ran: the wizard's, made before the first device and the
// first message, so the Devices card said "1 person not receiving" and
// the Deliveries card "nothing published" beside lists that showed the
// admin receiving and five deliveries. Now Current works out again, for
// every answer, each check that only reads what Skirl holds itself, with
// the functions the lists use (Devices is the device list; the delivery
// counts are Overview's). Two come from the stored run only: the database
// check, which writes to test, and push-reach, which opens connections to
// the push services, so it runs only on its schedule, when an admin has
// Skirl open and the run is old (both trying only the push services the
// devices use), or when an admin asks (README.md's Privacy).

// storedOnly are the checks Current takes from the stored run.
var storedOnly = map[string]bool{"database": true, "push-reach": true}

// step is one check of a run.
type step struct {
	id string
	fn func(context.Context) Check
}

// check runs the step within CheckTimeout: no check may hang.
func (s step) check(ctx context.Context) Check {
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	return s.fn(ctx)
}

// steps are the checks in the order of a run. The checks that count
// devices count one device list, read once.
func (r *Runner) steps(scope Scope) []step {
	list := &deviceList{r: r}
	return []step{
		{"database", r.database},
		{"trusted-proxies", r.trustedProxies},
		{"push-keys", r.pushKeys},
		{"push-reach", func(ctx context.Context) Check { return r.pushReach(ctx, scope) }},
		{"devices", func(ctx context.Context) Check { return r.devices(list.get(ctx)) }},
		{"device-sign-ins", func(ctx context.Context) Check { return deviceSignIns(list.get(ctx)) }},
		{"deliveries", r.deliveries},
		{"admin-sends", r.adminSends},
		{"requests", r.requests},
	}
}

// deviceList reads the device list once for the checks of one pass.
type deviceList struct {
	r    *Runner
	once sync.Once
	sum  Summary
	err  error
}

func (l *deviceList) get(ctx context.Context) (Summary, error) {
	l.once.Do(func() { l.sum, l.err = l.r.Devices(ctx) })
	return l.sum, l.err
}

// Devices is the device list the admin's pages show (GET
// /api/v1/admin/devices), and the one the devices checks count.
func (r *Runner) Devices(ctx context.Context) (Summary, error) {
	previous := ""
	if r.cfg.PreviousKey != nil {
		previous = r.cfg.PreviousKey()
	}
	return SummariseAt(ctx, r.cfg.Store, r.cfg.WorkspaceID, r.cfg.WorkerBuild, r.cfg.Now().Unix(), previous)
}

// Current is the last stored run, its checks in a run's order, with every
// check but the database and push-reach worked out now; nil when no run
// is stored. Its time stays the run's. It never opens a connection.
func (r *Runner) Current(ctx context.Context) (*Run, error) {
	last, err := r.Last(ctx)
	if err != nil || last == nil {
		return last, err
	}
	kept := make(map[string]Check, len(last.Checks))
	for _, c := range last.Checks {
		kept[c.ID] = c
	}
	out := &Run{At: last.At}
	// The scope does not matter: push-reach is never run here.
	for _, s := range r.steps(Unattended) {
		if !storedOnly[s.id] {
			out.Checks = append(out.Checks, s.check(ctx))
		} else if c, ok := kept[s.id]; ok {
			out.Checks = append(out.Checks, c)
		}
	}
	return out, nil
}
