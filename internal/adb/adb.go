// Package adb wraps the system adb command line.
//
// YousjPhone P0 deliberately reuses the system adb binary (exec call) instead
// of writing its own adb client (see pinky-research REPORT §7.1 step 3).
// All commands go through Runner so tests and the no-device simulation can
// substitute a fake adb script via YOUSJPHONE_ADB.
package adb

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Runner executes adb with the given arguments and returns stdout.
// Stderr is merged into the returned error for diagnosability.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// DefaultRunner builds a Runner that execs the adb binary at bin.
func DefaultRunner(bin string) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		out, err := cmd.Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return out, fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(ee.Stderr)))
			}
			return out, fmt.Errorf("adb %s: %w", strings.Join(args, " "), err)
		}
		return out, nil
	}
}

// Client is a thin wrapper around one adb binary, optionally bound to one
// device serial (empty serial = adb's default device selection).
type Client struct {
	Bin    string
	Serial string
	Run    Runner
}

// New returns a Client using bin (default "adb") and serial.
func New(bin, serial string) *Client {
	if bin == "" {
		bin = "adb"
	}
	return &Client{Bin: bin, Serial: serial, Run: DefaultRunner(bin)}
}

// args prefixes -s <serial> when a serial is bound.
func (c *Client) args(args ...string) []string {
	if c.Serial != "" {
		return append([]string{"-s", c.Serial}, args...)
	}
	return args
}

// exec runs adb with the client's serial prefix.
func (c *Client) exec(ctx context.Context, args ...string) ([]byte, error) {
	return c.Run(ctx, c.args(args...)...)
}

// Device is one line of `adb devices -l` output.
type Device struct {
	Serial      string
	State       string // device | offline | unauthorized | ...
	Product     string
	Model       string
	Device      string
	TransportID string
}

// Devices lists connected devices (`adb devices -l`).
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	out, err := c.Run(ctx, "devices", "-l")
	if err != nil {
		return nil, err
	}
	var devs []Device
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		d := Device{Serial: fields[0], State: fields[1]}
		for _, f := range fields[2:] {
			kv := strings.SplitN(f, ":", 2)
			if len(kv) != 2 {
				continue
			}
			switch kv[0] {
			case "product":
				d.Product = kv[1]
			case "model":
				d.Model = kv[1]
			case "device":
				d.Device = kv[1]
			case "transport_id":
				d.TransportID = kv[1]
			}
		}
		devs = append(devs, d)
	}
	return devs, nil
}

// Shell runs `adb shell <cmd>` and returns stdout.
func (c *Client) Shell(ctx context.Context, cmd string) ([]byte, error) {
	return c.exec(ctx, "shell", cmd)
}

// ExecOut runs `adb exec-out <args...>` (binary-safe stdout, used for screencap
// and uiautomator dump).
func (c *Client) ExecOut(ctx context.Context, args ...string) ([]byte, error) {
	return c.exec(ctx, append([]string{"exec-out"}, args...)...)
}

// Push runs `adb push <local> <remote>`.
func (c *Client) Push(ctx context.Context, local, remote string) error {
	_, err := c.exec(ctx, "push", local, remote)
	return err
}

// Forward runs `adb forward tcp:<local> <remote>` and returns adb's stdout
// (for tcp:0 this is the chosen local port number).
func (c *Client) Forward(ctx context.Context, local, remote string) (string, error) {
	out, err := c.exec(ctx, "forward", local, remote)
	return strings.TrimSpace(string(out)), err
}

// Screencap captures a PNG screenshot of the given display.
// Uses `adb exec-out shell screencap -d <displayID> -p`.
// displayID 0 = main display. Returns raw PNG bytes.
func (c *Client) Screencap(ctx context.Context, displayID int) ([]byte, error) {
	return c.ExecOut(ctx, "shell", "screencap", "-d", fmt.Sprintf("%d", displayID), "-p")
}

// UIAutomatorDump dumps the accessibility tree as XML.
// Uses `adb exec-out uiautomator dump /dev/tty` so the XML comes back on
// stdout instead of a file on the device.
func (c *Client) UIAutomatorDump(ctx context.Context) ([]byte, error) {
	return c.ExecOut(ctx, "uiautomator", "dump", "/dev/tty")
}

// InputTap injects a tap on the MAIN display via adb input.
// NOTE: on Xiaomi HyperOS, adb-injected input to a virtual (non-main)
// display is discarded, so taps on the virtual display must go through the
// companion App (see internal/companion). This is only a fallback for the
// main display.
func (c *Client) InputTap(ctx context.Context, x, y int) error {
	_, err := c.Shell(ctx, fmt.Sprintf("input tap %d %d", x, y))
	return err
}

// InputSwipe injects a swipe on the main display via adb input.
func (c *Client) InputSwipe(ctx context.Context, x1, y1, x2, y2, durationMs int) error {
	_, err := c.Shell(ctx, fmt.Sprintf("input swipe %d %d %d %d %d", x1, y1, x2, y2, durationMs))
	return err
}

// InputKey injects a key event by Android keycode on the main display.
func (c *Client) InputKey(ctx context.Context, keycode int) error {
	_, err := c.Shell(ctx, fmt.Sprintf("input keyevent %d", keycode))
	return err
}

// InputText types ASCII-only text via `adb shell input text`.
// The text is URL-escaped the way `input text` expects (%s for space,
// %XX for other special chars). Non-ASCII text is rejected: `input text`
// cannot type Chinese; Chinese input must go through the companion App's
// set_text (see internal/companion) — this is a documented P0 limitation.
func (c *Client) InputText(ctx context.Context, text string) error {
	for _, r := range text {
		if r > 127 {
			return fmt.Errorf("adb input text cannot type non-ASCII text %q; use the companion App set_text instead", text)
		}
	}
	_, err := c.Shell(ctx, "input text "+escapeInputText(text))
	return err
}

func escapeInputText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == ' ':
			b.WriteString("%s")
		case r == '%':
			b.WriteString("%25")
		case r == '\'' || r == '"' || r == '\\' || r == '$' || r == '`' || r == ';' || r == '&' || r == '|' || r == '(' || r == ')' || r == '<' || r == '>':
			fmt.Fprintf(&b, "%%%02X", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// LaunchApp starts an app by package name on the device.
func (c *Client) LaunchApp(ctx context.Context, pkg string) error {
	_, err := c.Shell(ctx, fmt.Sprintf("monkey -p %s -c android.intent.category.LAUNCHER 1", pkg))
	return err
}

// DumpsysDisplay returns raw `dumpsys display` output (used to discover
// virtual display IDs).
func (c *Client) DumpsysDisplay(ctx context.Context) ([]byte, error) {
	return c.Shell(ctx, "dumpsys display")
}
