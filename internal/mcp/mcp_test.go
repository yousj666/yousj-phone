package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/yousj666/yousj-phone/internal/adb"
	"github.com/yousj666/yousj-phone/internal/gateway"
)

const testXML = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" text="" resource-id="" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">
    <node index="0" text="付款 ¥99.00" resource-id="com.test:id/pay" class="android.widget.Button" bounds="[440,1800][640,1900]" clickable="true" />
    <node index="1" text="取消" resource-id="com.test:id/cancel" class="android.widget.Button" bounds="[440,1950][640,2050]" clickable="true" />
  </node>
</hierarchy>`

// fakePNG is a minimal 1x1 transparent PNG.
var fakePNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func testEngine(t *testing.T) *gateway.Engine {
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
	eng, err := gateway.NewEngine(a, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return eng
}

func TestToolsListAndObserve(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	eng := testEngine(t)
	srv := New(eng)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := srv.srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = serverSession.Close() }()
	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = clientSession.Close() }()

	list, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 6 {
		t.Fatalf("want 6 tools, got %d", len(list.Tools))
	}
	names := map[string]bool{}
	for _, tl := range list.Tools {
		names[tl.Name] = true
	}
	for _, want := range []string{"observe", "tap", "swipe", "type", "key", "launch"} {
		if !names[want] {
			t.Errorf("missing tool %q", want)
		}
	}

	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "observe"})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("observe returned error: %v", res.Content)
	}
	var out ObserveOut
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Nodes != 3 {
		t.Fatalf("want 3 nodes, got %d", out.Nodes)
	}
	if !strings.Contains(out.Text, "付款") {
		t.Fatalf("observe text should contain 付款, got %q", out.Text)
	}
}

func TestTapSubmitReturnsApprovalPending(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	eng := testEngine(t)
	srv := New(eng)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := srv.srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = serverSession.Close() }()
	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = clientSession.Close() }()

	// Tap the center of the "付款 ¥99.00" button (540, 1850).
	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "tap",
		Arguments: map[string]any{"x": 540, "y": 1850},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("tap returned error: %v", res.Content)
	}
	var out ActionOut
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Status != "approval_pending" {
		t.Fatalf("want approval_pending, got %+v", out)
	}
	if out.ApprovalID == "" {
		t.Fatal("want a non-empty approval_id")
	}
}
