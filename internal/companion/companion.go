// Package companion speaks the YousjPhone companion App's JSON-lines protocol
// over an adb-forwarded abstract Unix socket.
//
// The companion App (written by another agent in android/, not here) runs an
// AccessibilityService and listens on abstract socket @yousjphone_companion.
// It is the ONLY way to inject input on the virtual display: Xiaomi HyperOS
// discards adb-injected input to non-main displays (pinky issue #48), so
// tap/swipe/long_press on the virtual display must go through
// dispatchGesture(setDisplayId) in the companion App.
//
// Protocol (JSON lines, coordinates are target-display physical pixels):
//
//	{"id":1,"cmd":"ping"} -> {"id":1,"ok":true}
//	{"id":2,"cmd":"gesture","type":"tap","x":540,"y":1200,"displayId":1,"durationMs":50}
//	{"id":3,"cmd":"gesture","type":"swipe","x1":100,"y1":800,"x2":100,"y2":300,"displayId":1,"durationMs":300}
//	{"id":4,"cmd":"gesture","type":"long_press","x":540,"y":1200,"displayId":1,"durationMs":500}
//	{"id":5,"cmd":"set_text","text":"你好","displayId":1}
//	{"id":6,"cmd":"tree"} -> P1: {"id":6,"ok":false,"error":"not implemented"}
package companion

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yousj666/yousj-phone/internal/adb"
)

// SocketName is the abstract Unix socket the companion App listens on.
const SocketName = "yousjphone_companion"

// Request is one JSON-lines request to the companion App.
type Request struct {
	ID         int    `json:"id"`
	Cmd        string `json:"cmd"`
	Type       string `json:"type,omitempty"`
	X          int    `json:"x,omitempty"`
	Y          int    `json:"y,omitempty"`
	X1         int    `json:"x1,omitempty"`
	Y1         int    `json:"y1,omitempty"`
	X2         int    `json:"x2,omitempty"`
	Y2         int    `json:"y2,omitempty"`
	DisplayID  int    `json:"displayId,omitempty"`
	DurationMs int    `json:"durationMs,omitempty"`
	Text       string `json:"text,omitempty"`
}

// Response is one JSON-lines reply from the companion App.
type Response struct {
	ID    int    `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Client is a connection to the companion App via adb forward.
type Client struct {
	conn   net.Conn
	r      *bufio.Reader
	w      *bufio.Writer
	mu     sync.Mutex
	nextID int
}

// ForwardAndDial sets up `adb forward tcp:0 localabstract:<socket>` and dials
// the chosen localhost port. The caller owns the returned Client (Close it).
// The forward is left in place for the lifetime of the process; P1 can remove
// it with `adb forward --remove tcp:<port>`.
func ForwardAndDial(ctx context.Context, a *adb.Client) (*Client, error) {
	out, err := a.Forward(ctx, "tcp:0", "localabstract:"+SocketName)
	if err != nil {
		return nil, fmt.Errorf("adb forward to companion socket: %w", err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return nil, fmt.Errorf("adb forward returned unparsable port %q: %w", out, err)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("dial companion on 127.0.0.1:%d: %w", port, err)
	}
	return &Client{
		conn: conn,
		r:    bufio.NewReader(conn),
		w:    bufio.NewWriter(conn),
	}, nil
}

// DialAddr connects directly to an already-forwarded localhost port.
// Used by tests and by the simulated end-to-end run.
func DialAddr(addr string) (*Client, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, r: bufio.NewReader(conn), w: bufio.NewWriter(conn)}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// call sends one request and waits for the matching response line.
func (c *Client) call(ctx context.Context, req Request) (Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	req.ID = c.nextID
	raw, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	deadline := time.Now().Add(10 * time.Second)
	if dl, ok := ctx.Deadline(); ok {
		deadline = dl
	}
	_ = c.conn.SetDeadline(deadline)
	if _, err := c.w.Write(append(raw, '\n')); err != nil {
		return Response{}, err
	}
	if err := c.w.Flush(); err != nil {
		return Response{}, err
	}
	line, err := c.r.ReadString('\n')
	if err != nil {
		return Response{}, fmt.Errorf("read companion reply: %w", err)
	}
	var resp Response
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return Response{}, fmt.Errorf("parse companion reply %q: %w", strings.TrimSpace(line), err)
	}
	if resp.ID != req.ID {
		return Response{}, fmt.Errorf("companion reply id %d != request id %d", resp.ID, req.ID)
	}
	if !resp.OK {
		return resp, fmt.Errorf("companion error: %s", resp.Error)
	}
	return resp, nil
}

// Ping checks the companion App is reachable.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.call(ctx, Request{Cmd: "ping"})
	return err
}

// Tap injects a tap on the given display at physical pixels (x,y).
func (c *Client) Tap(ctx context.Context, x, y, displayID int) error {
	_, err := c.call(ctx, Request{Cmd: "gesture", Type: "tap", X: x, Y: y, DisplayID: displayID, DurationMs: 50})
	return err
}

// Swipe injects a swipe on the given display.
func (c *Client) Swipe(ctx context.Context, x1, y1, x2, y2, displayID, durationMs int) error {
	_, err := c.call(ctx, Request{Cmd: "gesture", Type: "swipe", X1: x1, Y1: y1, X2: x2, Y2: y2, DisplayID: displayID, DurationMs: durationMs})
	return err
}

// LongPress injects a long press on the given display.
func (c *Client) LongPress(ctx context.Context, x, y, displayID, durationMs int) error {
	_, err := c.call(ctx, Request{Cmd: "gesture", Type: "long_press", X: x, Y: y, DisplayID: displayID, DurationMs: durationMs})
	return err
}

// SetText types text (including Chinese) via the companion's
// AccessibilityService ACTION_SET_TEXT. This is the correct Chinese input
// path; adb shell input cannot type Chinese.
func (c *Client) SetText(ctx context.Context, text string, displayID int) error {
	_, err := c.call(ctx, Request{Cmd: "set_text", Text: text, DisplayID: displayID})
	return err
}

// Tree asks the companion for the accessibility tree of the display.
// P1: the companion currently replies {"ok":false,"error":"not implemented"};
// the error is surfaced as-is so callers fall back to `uiautomator dump`.
func (c *Client) Tree(ctx context.Context, displayID int) error {
	_, err := c.call(ctx, Request{Cmd: "tree", DisplayID: displayID})
	return err
}
