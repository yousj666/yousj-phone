// Package display manages displays on the phone: the main display and the
// hidden virtual display created by the scrcpy server (new_display).
//
// Display discovery is done by diffing `dumpsys display` before and after
// starting the scrcpy server. Screenshots always target an explicit display
// ID via `adb shell screencap -d <id> -p`.
package display

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/yousj666/yousj-phone/internal/adb"
	"github.com/yousj666/yousj-phone/internal/scrcpy"
)

// Display is one Android display.
type Display struct {
	ID      int
	Width   int
	Height  int
	DPI     int
	Virtual bool // true when created by scrcpy new_display (hidden from user)
}

// Manager owns the virtual display lifecycle for one device.
type Manager struct {
	ADB     *adb.Client
	server  *scrcpy.Server
	Virtual *Display // nil until CreateVirtual succeeds
}

// displayLineRe matches dumpsys display lines such as:
// "  Display 1:" / "Display 0: ...". Only the leading "Display N:" form is used.
var displayLineRe = regexp.MustCompile(`(?m)^\s*Display (\d+):`)

// ListDisplayIDs parses `dumpsys display` output into sorted display IDs.
func ListDisplayIDs(ctx context.Context, a *adb.Client) ([]int, error) {
	raw, err := a.DumpsysDisplay(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	for _, m := range displayLineRe.FindAllStringSubmatch(string(raw), -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		seen[n] = true
	}
	var ids []int
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids, nil
}

// CreateVirtual pushes the scrcpy server jar, starts the server with
// new_display, and waits until a new display ID appears in dumpsys.
// It returns the new virtual display. The server keeps running until Stop.
func (m *Manager) CreateVirtual(ctx context.Context, spec scrcpy.DisplaySpec) (*Display, error) {
	before, err := ListDisplayIDs(ctx, m.ADB)
	if err != nil {
		return nil, fmt.Errorf("list displays before: %w", err)
	}
	beforeSet := map[int]bool{}
	for _, id := range before {
		beforeSet[id] = true
	}

	jar, err := scrcpy.LocalJarPath()
	if err != nil {
		return nil, err
	}
	if err := scrcpy.Push(ctx, m.ADB, jar); err != nil {
		return nil, fmt.Errorf("push scrcpy server: %w", err)
	}
	srv, err := scrcpy.Start(ctx, m.ADB.Bin, m.ADB.Serial, spec)
	if err != nil {
		return nil, err
	}
	m.server = srv

	// Poll dumpsys for the new display (server needs a moment to create it).
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		after, err := ListDisplayIDs(ctx, m.ADB)
		if err == nil {
			for _, id := range after {
				if !beforeSet[id] {
					d := &Display{ID: id, Width: spec.Width, Height: spec.Height, DPI: spec.DPI, Virtual: true}
					m.Virtual = d
					return d, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			_ = srv.Stop()
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	_ = srv.Stop()
	m.server = nil
	return nil, fmt.Errorf("virtual display did not appear within 15s (before=%v)", before)
}

// Screenshot captures a PNG of the given display.
func (m *Manager) Screenshot(ctx context.Context, displayID int) ([]byte, error) {
	return m.ADB.Screencap(ctx, displayID)
}

// Stop stops the scrcpy server (the virtual display goes away with it).
func (m *Manager) Stop() error {
	if m.server == nil {
		return nil
	}
	err := m.server.Stop()
	m.server = nil
	m.Virtual = nil
	return err
}
