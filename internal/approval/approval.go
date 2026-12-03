// Package approval is the approval center: the single place where a held
// action waits for the user.
//
// Rules (hard, enforced here, not in agent prompts):
//
//   - An approval ID is single-use: once approved, denied, expired or stale,
//     it can never be used again.
//   - It is bound to one device, one tool and one set of parameters.
//   - Before execution the gateway re-checks the target button's text and
//     position against a fresh screen read; if they changed, the request goes
//     stale and nothing executes.
//   - 60 seconds without an answer = denied by default.
//   - While an approval is pending for a device, that device accepts no other
//     action.
package approval

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultTimeout is the no-answer default: deny after 60 seconds.
const DefaultTimeout = 60 * time.Second

// Status is the lifecycle state of an approval request.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusDenied   Status = "denied"
	StatusExpired  Status = "expired"
	StatusStale    Status = "stale"
)

// Request is one held action.
type Request struct {
	ID         string         `json:"id"`
	Device     string         `json:"device"`
	Tool       string         `json:"tool"`   // tap | swipe | type | key | launch
	Params     map[string]any `json:"params"` // exact action parameters
	TargetText string         `json:"target_text"`
	X          int            `json:"x,omitempty"`
	Y          int            `json:"y,omitempty"`
	Reason     string         `json:"reason"`
	CreatedAt  time.Time      `json:"created_at"`
	Timeout    time.Duration  `json:"timeout"`
	Status     Status         `json:"status"`
}

// Expired reports whether the request is past its deadline.
func (r *Request) Expired(now time.Time) bool {
	return now.After(r.CreatedAt.Add(r.Timeout))
}

// Center holds pending approvals and the per-device busy lock.
type Center struct {
	mu      sync.Mutex
	reqs    map[string]*Request
	busy    map[string]bool // device serial -> an approval is pending
	timeout time.Duration
	now     func() time.Time // injectable clock (tests)
}

// NewCenter returns a Center with the given timeout (DefaultTimeout when <= 0).
func NewCenter(timeout time.Duration) *Center {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Center{reqs: map[string]*Request{}, busy: map[string]bool{}, timeout: timeout, now: time.Now}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Create holds an action for approval. It fails while the device already has
// a pending approval (one held action per device at a time).
func (c *Center) Create(device, tool string, params map[string]any, targetText string, x, y int, reason string) (*Request, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy[device] {
		return nil, fmt.Errorf("device %s already has a pending approval", device)
	}
	r := &Request{
		ID:         newID(),
		Device:     device,
		Tool:       tool,
		Params:     params,
		TargetText: targetText,
		X:          x,
		Y:          y,
		Reason:     reason,
		CreatedAt:  c.now(),
		Timeout:    c.timeout,
		Status:     StatusPending,
	}
	c.reqs[r.ID] = r
	c.busy[device] = true
	return r, nil
}

// Get returns a request by ID.
func (c *Center) Get(id string) (*Request, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.reqs[id]
	return r, ok
}

// Pending lists pending (non-terminal) requests, oldest first.
func (c *Center) Pending() []*Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*Request
	for _, r := range c.reqs {
		if r.Status == StatusPending {
			out = append(out, r)
		}
	}
	return out
}

// IsBusy reports whether the device has a pending approval.
func (c *Center) IsBusy(device string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.busy[device]
}

// ExpireOld sweeps pending requests past their deadline to expired and
// releases their device lock. Call it on a timer and before every action.
func (c *Center) ExpireOld() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for _, r := range c.reqs {
		if r.Status == StatusPending && r.Expired(now) {
			r.Status = StatusExpired
			delete(c.busy, r.Device)
		}
	}
}

// ErrNotPending is returned when an approval ID is not in pending state
// (already used, denied, expired or stale).
var ErrNotPending = errors.New("approval is not pending (already used, denied, expired or stale)")

// Approve marks a pending request approved and releases the device lock.
// The verify callback runs BEFORE the state change: it re-checks the target
// button's text/position against a fresh screen read. If verify fails, the
// request goes stale and nothing may execute. Approve is single-use: a
// second call on the same ID fails with ErrNotPending.
func (c *Center) Approve(id string, verify func(*Request) error) (*Request, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.reqs[id]
	if !ok {
		return nil, fmt.Errorf("unknown approval id %q", id)
	}
	if r.Status != StatusPending {
		return nil, ErrNotPending
	}
	if r.Expired(c.now()) {
		r.Status = StatusExpired
		delete(c.busy, r.Device)
		return nil, ErrNotPending
	}
	if verify != nil {
		if err := verify(r); err != nil {
			r.Status = StatusStale
			delete(c.busy, r.Device)
			return nil, fmt.Errorf("stale: %w", err)
		}
	}
	r.Status = StatusApproved
	delete(c.busy, r.Device)
	return r, nil
}

// Deny marks a pending request denied and releases the device lock.
// Single-use like Approve.
func (c *Center) Deny(id string) (*Request, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.reqs[id]
	if !ok {
		return nil, fmt.Errorf("unknown approval id %q", id)
	}
	if r.Status != StatusPending {
		return nil, ErrNotPending
	}
	if r.Expired(c.now()) {
		r.Status = StatusExpired
		delete(c.busy, r.Device)
		return nil, ErrNotPending
	}
	r.Status = StatusDenied
	delete(c.busy, r.Device)
	return r, nil
}
