package companion

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeCompanion is a minimal in-test stand-in for the companion App: it
// answers ping/gesture/set_text with ok and tree with not implemented.
func fakeCompanion(t *testing.T) (addr string, log *[]string, stop func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	done := make(chan struct{})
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
					lines = append(lines, strings.TrimSpace(line))
					var req Request
					if err := json.Unmarshal([]byte(line), &req); err != nil {
						return
					}
					resp := Response{ID: req.ID, OK: true}
					if req.Cmd == "tree" {
						resp = Response{ID: req.ID, OK: false, Error: "not implemented"}
					}
					raw, _ := json.Marshal(resp)
					fmt.Fprintf(w, "%s\n", raw)
					_ = w.Flush()
				}
			}(conn)
		}
	}()
	_ = done
	return ln.Addr().String(), &lines, func() { ln.Close() }
}

func TestPingGestureSetText(t *testing.T) {
	addr, log, stop := fakeCompanion(t)
	defer stop()
	c, err := DialAddr(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Tap(ctx, 540, 1200, 1); err != nil {
		t.Fatal(err)
	}
	if err := c.Swipe(ctx, 100, 800, 100, 300, 1, 300); err != nil {
		t.Fatal(err)
	}
	if err := c.LongPress(ctx, 540, 1200, 1, 500); err != nil {
		t.Fatal(err)
	}
	if err := c.SetText(ctx, "你好", 1); err != nil {
		t.Fatal(err)
	}
	if len(*log) != 5 {
		t.Fatalf("want 5 protocol lines, got %d: %v", len(*log), *log)
	}
	var tapReq Request
	if err := json.Unmarshal([]byte((*log)[1]), &tapReq); err != nil {
		t.Fatal(err)
	}
	if tapReq.Cmd != "gesture" || tapReq.Type != "tap" || tapReq.X != 540 || tapReq.Y != 1200 || tapReq.DisplayID != 1 || tapReq.DurationMs != 50 {
		t.Fatalf("bad tap request: %+v", tapReq)
	}
}

func TestTreeNotImplementedSurfaced(t *testing.T) {
	addr, _, stop := fakeCompanion(t)
	defer stop()
	c, err := DialAddr(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	err = c.Tree(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("want 'not implemented' error, got %v", err)
	}
}
