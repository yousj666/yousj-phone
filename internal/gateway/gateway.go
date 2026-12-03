// Package gateway is the execution engine: the only path from an agent tool
// call to the phone. Every action flows through it:
//
//	tool call -> policy check -> (ask: hold in approval center)
//	          -> execute (virtual display via companion, main via adb)
//	          -> observe again -> record (screenshot + JSONL, local only)
//
// The approval HTTP server (127.0.0.1 only) is also here: the user approves
// or denies a held action at POST /approve/:id and POST /deny/:id. Approving
// re-verifies the target button against a fresh screen read and then executes
// the stored action immediately — the agent does not get a second chance to
// change the parameters.
package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yousj666/yousj-phone/internal/adb"
	"github.com/yousj666/yousj-phone/internal/approval"
	"github.com/yousj666/yousj-phone/internal/companion"
	"github.com/yousj666/yousj-phone/internal/display"
	"github.com/yousj666/yousj-phone/internal/history"
	"github.com/yousj666/yousj-phone/internal/policy"
	"github.com/yousj666/yousj-phone/internal/scrcpy"
	"github.com/yousj666/yousj-phone/internal/uiauto"
)

// ActionResult is returned to the agent for every mutating tool call.
type ActionResult struct {
	Status     string `json:"status"` // ok | approval_pending | denied | stale | busy | error
	ApprovalID string `json:"approval_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Message    string `json:"message,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
	DisplayID  int    `json:"display_id,omitempty"`
}

// ObserveResult is the read-only screen snapshot returned by observe.
type ObserveResult struct {
	DisplayID  int    `json:"display_id"`
	Nodes      int    `json:"nodes"`
	Text       string `json:"text"`
	Summary    string `json:"summary"`
	Screenshot string `json:"screenshot,omitempty"`
}

// Engine ties the device, policy, approval center and history together.
type Engine struct {
	ADB        *adb.Client
	DisplayMgr *display.Manager
	Approvals  *approval.Center
	History    *history.Run
	Serial     string
	// CompanionAddr, when set, dials the companion directly (tests and the
	// simulated run) instead of setting up `adb forward`.
	CompanionAddr string

	mu        sync.Mutex // serializes all actions on the device
	comp      *companion.Client
	lastTree  *uiauto.Node
	virtual   *display.Display
	connected bool
}

// NewEngine builds an Engine. historyBaseDir "" means the default runs dir.
func NewEngine(a *adb.Client, historyBaseDir string) (*Engine, error) {
	run, err := history.NewRun(historyBaseDir)
	if err != nil {
		return nil, err
	}
	return &Engine{
		ADB:        a,
		DisplayMgr: &display.Manager{ADB: a},
		Approvals:  approval.NewCenter(approval.DefaultTimeout),
		History:    run,
		Serial:     a.Serial,
	}, nil
}

// CheckDevice marks the engine connected when the serial is visible in
// `adb devices`.
func (e *Engine) CheckDevice(ctx context.Context) error {
	devs, err := e.ADB.Devices(ctx)
	if err != nil {
		return err
	}
	for _, d := range devs {
		if e.Serial == "" || d.Serial == e.Serial {
			if d.State != "device" {
				return fmt.Errorf("device %s state %q (not ready)", d.Serial, d.State)
			}
			if e.Serial == "" {
				e.Serial = d.Serial
				e.ADB.Serial = d.Serial
			}
			e.connected = true
			return nil
		}
	}
	return fmt.Errorf("device %q not found in adb devices", e.Serial)
}

// Connected reports whether a device was found.
func (e *Engine) Connected() bool { return e.connected }

// VirtualDisplay returns the virtual display, or nil.
func (e *Engine) VirtualDisplay() *display.Display { return e.virtual }

// InitVirtualDisplay creates the hidden virtual display (scrcpy new_display).
// Call once at daemon startup. Width/height/dpi follow the phone (P0 default
// 1080x2400/240 matches the Xiaomi 17 Pro class).
func (e *Engine) InitVirtualDisplay(ctx context.Context, spec scrcpy.DisplaySpec) (*display.Display, error) {
	d, err := e.DisplayMgr.CreateVirtual(ctx, spec)
	if err != nil {
		return nil, err
	}
	e.virtual = d
	_ = e.History.Log("display.create_virtual", map[string]any{"display_id": d.ID, "w": d.Width, "h": d.Height, "dpi": d.DPI}, "ok", nil)
	return d, nil
}

// Close stops the virtual display server and the history log.
func (e *Engine) Close() error {
	_ = e.DisplayMgr.Stop()
	if e.comp != nil {
		_ = e.comp.Close()
	}
	return e.History.Close()
}

func (e *Engine) displayID() int {
	if e.virtual != nil {
		return e.virtual.ID
	}
	return 0
}

// ensureCompanion dials the companion App (once, lazily).
func (e *Engine) ensureCompanion(ctx context.Context) (*companion.Client, error) {
	if e.comp != nil {
		return e.comp, nil
	}
	var c *companion.Client
	var err error
	if e.CompanionAddr != "" {
		c, err = companion.DialAddr(e.CompanionAddr)
	} else {
		c, err = companion.ForwardAndDial(ctx, e.ADB)
	}
	if err != nil {
		return nil, err
	}
	if err := c.Ping(ctx); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("companion ping failed: %w", err)
	}
	e.comp = c
	return c, nil
}

// Observe dumps the tree and screenshots the active display.
func (e *Engine) Observe(ctx context.Context) (ObserveResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.observeLocked(ctx)
}

func (e *Engine) observeLocked(ctx context.Context) (ObserveResult, error) {
	tree, err := uiauto.Dump(ctx, e.ADB)
	if err != nil {
		return ObserveResult{}, fmt.Errorf("uiautomator dump: %w", err)
	}
	e.lastTree = tree
	res := ObserveResult{
		DisplayID: e.displayID(),
		Nodes:     len(tree.Flatten()),
		Text:      tree.AllText(),
		Summary:   tree.Summary(),
	}
	png, err := e.DisplayMgr.Screenshot(ctx, res.DisplayID)
	if err == nil && len(png) > 0 {
		if p, err2 := e.History.SaveScreenshot("observe", png); err2 == nil {
			res.Screenshot = p
		}
	}
	_ = e.History.Log("observe", map[string]any{"display_id": res.DisplayID}, "ok", map[string]any{"nodes": res.Nodes, "screenshot": res.Screenshot})
	return res, nil
}

// targetText resolves the text of the node under (x,y) from the last tree.
func (e *Engine) targetText(x, y int) string {
	if e.lastTree == nil {
		return ""
	}
	n := e.lastTree.NodeAt(x, y)
	if n == nil {
		return ""
	}
	if n.Text != "" {
		return n.Text
	}
	return n.ContentDesc
}

// Tap presses (x,y) on the active display, with policy + approval gating.
func (e *Engine) Tap(ctx context.Context, x, y int) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Approvals.ExpireOld()
	if e.Approvals.IsBusy(e.Serial) {
		return ActionResult{Status: "busy", Reason: "another approval is pending for this device"}, nil
	}
	// Fresh tree so the target text is current.
	if _, err := e.observeLocked(ctx); err != nil {
		return ActionResult{}, err
	}
	target := e.targetText(x, y)
	verdict := policy.Check(target, e.lastTree.AllText())
	if verdict.Decision == policy.Ask {
		req, err := e.Approvals.Create(e.Serial, "tap",
			map[string]any{"x": x, "y": y}, target, x, y, verdict.Reason)
		if err != nil {
			return ActionResult{}, err
		}
		_ = e.History.Log("tap", map[string]any{"x": x, "y": y, "target": target}, "approval_pending", map[string]any{"approval_id": req.ID, "reason": verdict.Reason})
		return ActionResult{Status: "approval_pending", ApprovalID: req.ID, Reason: verdict.Reason, DisplayID: e.displayID()}, nil
	}
	if err := e.doTap(ctx, x, y); err != nil {
		return ActionResult{}, err
	}
	shot, _ := e.observeLocked(ctx)
	_ = e.History.Log("tap", map[string]any{"x": x, "y": y, "target": target}, "ok", nil)
	return ActionResult{Status: "ok", Message: fmt.Sprintf("tapped (%d,%d) %q", x, y, target), Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
}

// doTap injects the tap without any policy check (used after approval).
// Virtual display: companion only (HyperOS drops adb input there).
// Main display: companion if connected, else adb input fallback.
func (e *Engine) doTap(ctx context.Context, x, y int) error {
	if e.virtual != nil {
		c, err := e.ensureCompanion(ctx)
		if err != nil {
			return fmt.Errorf("virtual display input needs the companion App: %w", err)
		}
		return c.Tap(ctx, x, y, e.virtual.ID)
	}
	if e.comp != nil {
		if err := e.comp.Tap(ctx, x, y, 0); err == nil {
			return nil
		}
	}
	return e.ADB.InputTap(ctx, x, y)
}

// Swipe injects a swipe. Swipes are not submit actions, so no approval gate.
func (e *Engine) Swipe(ctx context.Context, x1, y1, x2, y2, durationMs int) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Approvals.ExpireOld()
	if e.Approvals.IsBusy(e.Serial) {
		return ActionResult{Status: "busy", Reason: "another approval is pending for this device"}, nil
	}
	if durationMs <= 0 {
		durationMs = 300
	}
	if e.virtual != nil {
		c, err := e.ensureCompanion(ctx)
		if err != nil {
			return ActionResult{}, fmt.Errorf("virtual display input needs the companion App: %w", err)
		}
		if err := c.Swipe(ctx, x1, y1, x2, y2, e.virtual.ID, durationMs); err != nil {
			return ActionResult{}, err
		}
	} else if e.comp != nil {
		if err := e.comp.Swipe(ctx, x1, y1, x2, y2, 0, durationMs); err != nil {
			return ActionResult{}, err
		}
	} else if err := e.ADB.InputSwipe(ctx, x1, y1, x2, y2, durationMs); err != nil {
		return ActionResult{}, err
	}
	shot, _ := e.observeLocked(ctx)
	_ = e.History.Log("swipe", map[string]any{"x1": x1, "y1": y1, "x2": x2, "y2": y2, "durationMs": durationMs}, "ok", nil)
	return ActionResult{Status: "ok", Message: "swiped", Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
}

// Type types text into the focused field.
// Chinese goes through the companion App's set_text (ACTION_SET_TEXT).
// Without the companion, adb input text handles ASCII only; non-ASCII input
// is refused with a clear error — this is a documented P0 limitation, not
// silently mangled.
func (e *Engine) Type(ctx context.Context, text string) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Approvals.ExpireOld()
	if e.Approvals.IsBusy(e.Serial) {
		return ActionResult{Status: "busy", Reason: "another approval is pending for this device"}, nil
	}
	displayID := e.displayID()
	if e.comp != nil {
		if err := e.comp.SetText(ctx, text, displayID); err != nil {
			return ActionResult{}, err
		}
	} else if e.virtual != nil {
		c, err := e.ensureCompanion(ctx)
		if err != nil {
			return ActionResult{}, fmt.Errorf("typing on the virtual display needs the companion App: %w", err)
		}
		if err := c.SetText(ctx, text, displayID); err != nil {
			return ActionResult{}, err
		}
	} else if err := e.ADB.InputText(ctx, text); err != nil {
		return ActionResult{}, err
	}
	shot, _ := e.observeLocked(ctx)
	_ = e.History.Log("type", map[string]any{"len": len(text)}, "ok", nil)
	return ActionResult{Status: "ok", Message: "typed", Screenshot: shot.Screenshot, DisplayID: displayID}, nil
}

// Keycodes maps friendly key names to Android keycodes.
var Keycodes = map[string]int{
	"BACK": 4, "HOME": 3, "ENTER": 66, "TAB": 61, "DEL": 67, "DELETE": 67,
	"MENU": 82, "POWER": 26, "VOLUME_UP": 24, "VOLUME_DOWN": 25,
	"APP_SWITCH": 187, "SEARCH": 84, "ESCAPE": 111,
	"DPAD_UP": 19, "DPAD_DOWN": 20, "DPAD_LEFT": 21, "DPAD_RIGHT": 22, "DPAD_CENTER": 23,
}

// Key injects a key event by name (BACK, HOME, ENTER, …) or numeric keycode.
func (e *Engine) Key(ctx context.Context, key string) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Approvals.ExpireOld()
	if e.Approvals.IsBusy(e.Serial) {
		return ActionResult{Status: "busy", Reason: "another approval is pending for this device"}, nil
	}
	code, ok := Keycodes[strings.ToUpper(key)]
	if !ok {
		n, err := strconv.Atoi(key)
		if err != nil {
			return ActionResult{}, fmt.Errorf("unknown key %q (use BACK, HOME, ENTER, … or a numeric keycode)", key)
		}
		code = n
	}
	if err := e.ADB.InputKey(ctx, code); err != nil {
		return ActionResult{}, err
	}
	shot, _ := e.observeLocked(ctx)
	_ = e.History.Log("key", map[string]any{"key": key, "keycode": code}, "ok", nil)
	return ActionResult{Status: "ok", Message: fmt.Sprintf("key %s (%d)", key, code), Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
}

// Launch starts an app by package name.
func (e *Engine) Launch(ctx context.Context, pkg string) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Approvals.ExpireOld()
	if e.Approvals.IsBusy(e.Serial) {
		return ActionResult{Status: "busy", Reason: "another approval is pending for this device"}, nil
	}
	if err := e.ADB.LaunchApp(ctx, pkg); err != nil {
		return ActionResult{}, err
	}
	shot, _ := e.observeLocked(ctx)
	_ = e.History.Log("launch", map[string]any{"package": pkg}, "ok", nil)
	return ActionResult{Status: "ok", Message: "launched " + pkg, Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
}

// verifyTarget re-reads the screen and checks the held action's target
// button still has the same text at (nearly) the same position. A moved or
// renamed button means the screen changed under us: refuse to execute.
func (e *Engine) verifyTarget(ctx context.Context, req *approval.Request) error {
	tree, err := uiauto.Dump(ctx, e.ADB)
	if err != nil {
		return fmt.Errorf("re-read screen: %w", err)
	}
	for _, n := range tree.Flatten() {
		text := n.Text
		if text == "" {
			text = n.ContentDesc
		}
		if text != req.TargetText {
			continue
		}
		cx, cy := n.Bounds.Center()
		if math.Abs(float64(cx-req.X)) <= 60 && math.Abs(float64(cy-req.Y)) <= 60 {
			return nil
		}
		if n.Bounds.Contains(req.X, req.Y) {
			return nil
		}
	}
	return fmt.Errorf("target %q moved or changed since approval was requested", req.TargetText)
}

// Approve approves a held action, verifies the target, then executes it.
// The stored parameters are used verbatim — the agent cannot change them.
func (e *Engine) Approve(ctx context.Context, id string) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	req, err := e.Approvals.Approve(id, func(r *approval.Request) error {
		return e.verifyTarget(ctx, r)
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "stale:") {
			_ = e.History.Log("approve", map[string]any{"approval_id": id}, "stale", map[string]any{"error": err.Error()})
			return ActionResult{Status: "stale", Reason: err.Error()}, nil
		}
		return ActionResult{}, err
	}
	res, err := e.executeStored(ctx, req)
	if err != nil {
		return ActionResult{}, err
	}
	_ = e.History.Log("approve", map[string]any{"approval_id": id, "tool": req.Tool}, "ok", nil)
	return res, nil
}

// Deny denies a held action.
func (e *Engine) Deny(id string) (ActionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	req, err := e.Approvals.Deny(id)
	if err != nil {
		return ActionResult{}, err
	}
	_ = e.History.Log("deny", map[string]any{"approval_id": id, "tool": req.Tool}, "ok", nil)
	return ActionResult{Status: "denied", Message: "action denied: " + req.Tool}, nil
}

// executeStored runs a previously approved action without a policy re-check
// (the check already happened; the verify step already re-validated the target).
func (e *Engine) executeStored(ctx context.Context, req *approval.Request) (ActionResult, error) {
	switch req.Tool {
	case "tap":
		x := intParam(req.Params, "x")
		y := intParam(req.Params, "y")
		if err := e.doTap(ctx, x, y); err != nil {
			return ActionResult{}, err
		}
		shot, _ := e.observeLocked(ctx)
		return ActionResult{Status: "ok", Message: fmt.Sprintf("executed approved tap (%d,%d)", x, y), Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
	case "swipe":
		x1 := intParam(req.Params, "x1")
		y1 := intParam(req.Params, "y1")
		x2 := intParam(req.Params, "x2")
		y2 := intParam(req.Params, "y2")
		d := intParam(req.Params, "durationMs")
		if d <= 0 {
			d = 300
		}
		if e.virtual != nil {
			c, err := e.ensureCompanion(ctx)
			if err != nil {
				return ActionResult{}, err
			}
			if err := c.Swipe(ctx, x1, y1, x2, y2, e.virtual.ID, d); err != nil {
				return ActionResult{}, err
			}
		} else if err := e.ADB.InputSwipe(ctx, x1, y1, x2, y2, d); err != nil {
			return ActionResult{}, err
		}
		shot, _ := e.observeLocked(ctx)
		return ActionResult{Status: "ok", Message: "executed approved swipe", Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
	case "type":
		text, _ := req.Params["text"].(string)
		if e.comp != nil {
			if err := e.comp.SetText(ctx, text, e.displayID()); err != nil {
				return ActionResult{}, err
			}
		} else if err := e.ADB.InputText(ctx, text); err != nil {
			return ActionResult{}, err
		}
		shot, _ := e.observeLocked(ctx)
		return ActionResult{Status: "ok", Message: "executed approved type", Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
	case "key":
		key, _ := req.Params["key"].(string)
		code, ok := Keycodes[strings.ToUpper(key)]
		if !ok {
			code = intParam(req.Params, "keycode")
		}
		if err := e.ADB.InputKey(ctx, code); err != nil {
			return ActionResult{}, err
		}
		shot, _ := e.observeLocked(ctx)
		return ActionResult{Status: "ok", Message: "executed approved key", Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
	case "launch":
		pkg, _ := req.Params["package"].(string)
		if err := e.ADB.LaunchApp(ctx, pkg); err != nil {
			return ActionResult{}, err
		}
		shot, _ := e.observeLocked(ctx)
		return ActionResult{Status: "ok", Message: "executed approved launch", Screenshot: shot.Screenshot, DisplayID: e.displayID()}, nil
	default:
		return ActionResult{}, fmt.Errorf("unknown held tool %q", req.Tool)
	}
}

func intParam(params map[string]any, key string) int {
	switch v := params[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

// Status is the daemon status snapshot for `status` and GET /status.
type Status struct {
	Connected      bool                `json:"connected"`
	Serial         string              `json:"serial"`
	VirtualDisplay *display.Display    `json:"virtual_display,omitempty"`
	Pending        []*approval.Request `json:"pending_approvals"`
	RunDir         string              `json:"run_dir"`
}

// StatusSnapshot returns the current status.
func (e *Engine) StatusSnapshot() Status {
	e.Approvals.ExpireOld()
	return Status{
		Connected:      e.connected,
		Serial:         e.Serial,
		VirtualDisplay: e.virtual,
		Pending:        e.Approvals.Pending(),
		RunDir:         e.History.Dir,
	}
}

// ServeHTTP runs the approval gateway on 127.0.0.1 only:
// POST /approve/:id, POST /deny/:id, GET /status, GET /healthz.
func (e *Engine) ServeHTTP(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /approve/{id}", func(w http.ResponseWriter, r *http.Request) {
		res, err := e.Approve(r.Context(), r.PathValue("id"))
		writeJSON(w, res, err)
	})
	mux.HandleFunc("POST /deny/{id}", func(w http.ResponseWriter, r *http.Request) {
		res, err := e.Deny(r.PathValue("id"))
		writeJSON(w, res, err)
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, e.StatusSnapshot(), nil)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return srv.ListenAndServe()
}

func writeJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
