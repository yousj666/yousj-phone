package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yousj666/yousj-phone/internal/adb"
	"github.com/yousj666/yousj-phone/internal/companion"
	"github.com/yousj666/yousj-phone/internal/display"
)

const testXML = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" text="" resource-id="" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">
    <node index="0" text="付款 ¥99.00" resource-id="com.test:id/pay" class="android.widget.Button" bounds="[440,1800][640,1900]" clickable="true" />
    <node index="1" text="取消" resource-id="com.test:id/cancel" class="android.widget.Button" bounds="[440,1950][640,2050]" clickable="true" />
  </node>
</hierarchy>`

var fakePNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

// startFakeCompanion runs a minimal companion server on a random port and
// returns its address plus a channel receiving every request line.
func startFakeCompanion(t *testing.T) (string, <-chan companion.Request) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan companion.Request, 16)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				w := bufio.NewWriter(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					var req companion.Request
					if err := json.Unmarshal([]byte(line), &req); err != nil {
						return
					}
					ch <- req
					resp := companion.Response{ID: req.ID, OK: true}
					raw, _ := json.Marshal(resp)
					_, _ = w.Write(append(raw, '\n'))
					_ = w.Flush()
				}
			}(conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String(), ch
}

func testEngine(t *testing.T, companionAddr string) *Engine {
	t.Helper()
	a := &adb.Client{Bin: "adb", Serial: "test-serial", Run: func(ctx context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "uiautomator dump"):
			return []byte(testXML), nil
		case strings.Contains(joined, "screencap"):
			return fakePNG, nil
		default:
			return []byte("ok"), nil
		}
	}}
	eng, err := NewEngine(a, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	eng.CompanionAddr = companionAddr
	// Pretend the virtual display (id 1) already exists.
	eng.virtual = &display.Display{ID: 1, Width: 1080, Height: 2400, DPI: 240, Virtual: true}
	t.Cleanup(func() { _ = eng.Close() })
	return eng
}

func TestTapSubmitHeldThenApprovedAndExecuted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	compAddr, compCh := startFakeCompanion(t)
	eng := testEngine(t, compAddr)

	// Tap the center of "付款 ¥99.00" (540, 1850): must be held, not executed.
	res, err := eng.Tap(ctx, 540, 1850)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "approval_pending" || res.ApprovalID == "" {
		t.Fatalf("want approval_pending with id, got %+v", res)
	}
	// Nothing may have reached the companion yet.
	select {
	case req := <-compCh:
		if req.Cmd == "gesture" {
			t.Fatalf("gesture reached companion before approval: %+v", req)
		}
	case <-time.After(200 * time.Millisecond):
	}
	// A second action while approval is pending is refused (device busy).
	if res2, err := eng.Tap(ctx, 540, 2000); err != nil || res2.Status != "busy" {
		t.Fatalf("want busy while approval pending, got %+v / %v", res2, err)
	}

	// Approve: verify passes (same XML), the tap executes via the companion.
	approved, err := eng.Approve(ctx, res.ApprovalID)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != "ok" {
		t.Fatalf("want ok after approval, got %+v", approved)
	}
	// The companion must have received the tap gesture on display 1.
	deadline := time.After(2 * time.Second)
	sawTap := false
	for !sawTap {
		select {
		case req := <-compCh:
			if req.Cmd == "gesture" && req.Type == "tap" && req.X == 540 && req.Y == 1850 && req.DisplayID == 1 {
				sawTap = true
			}
		case <-deadline:
			t.Fatal("companion never received the approved tap gesture")
		}
	}
	// Approval IDs are single-use.
	if _, err := eng.Approve(ctx, res.ApprovalID); err == nil {
		t.Fatal("want error approving the same id twice")
	}
	// History: steps.jsonl + at least one screenshot landed on disk.
	entries, err := os.ReadDir(eng.History.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var sawLog, sawShot bool
	for _, e := range entries {
		if e.Name() == "steps.jsonl" {
			sawLog = true
		}
		if strings.HasSuffix(e.Name(), ".png") {
			sawShot = true
		}
	}
	if !sawLog || !sawShot {
		t.Fatalf("want steps.jsonl and a screenshot in %s, got %v", eng.History.Dir, entries)
	}
	steps, _ := os.ReadFile(filepath.Join(eng.History.Dir, "steps.jsonl"))
	if !strings.Contains(string(steps), "approval_pending") || !strings.Contains(string(steps), "approve") {
		t.Fatalf("steps.jsonl should record the hold and the approval, got:\n%s", steps)
	}
}

func TestTapCancelExecutesImmediately(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	compAddr, compCh := startFakeCompanion(t)
	eng := testEngine(t, compAddr)

	// Tap "取消" (540, 2000): harmless, executes at once.
	res, err := eng.Tap(ctx, 540, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "ok" {
		t.Fatalf("want ok, got %+v", res)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case req := <-compCh:
			if req.Cmd == "gesture" && req.Type == "tap" && req.X == 540 && req.Y == 2000 {
				return
			}
		case <-deadline:
			t.Fatal("companion never received the tap gesture")
		}
	}
}
