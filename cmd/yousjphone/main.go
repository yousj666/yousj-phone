// Command yousjphone is the YousjPhone daemon + CLI.
//
// Subcommands:
//
//	yousjphone daemon [--serial S] [--adb PATH] [--port 18778] [--width 1080 --height 2400 --dpi 240]
//	  Start the gateway: create the hidden virtual display, serve the approval
//	  HTTP gateway on 127.0.0.1:<port>, log every step locally.
//	yousjphone mcp [--serial S] [--adb PATH] [--port 18778]
//	  Serve the MCP server (observe/tap/swipe/type/key/launch) on stdio.
//	  The approval HTTP gateway runs in the same process (same engine),
//	  so `yousjphone approve <id>` reaches the held action.
//	yousjphone approve <id> [--gateway http://127.0.0.1:18778]
//	yousjphone deny <id> [--gateway http://127.0.0.1:18778]
//	  Approve/deny a held action from the terminal.
//	yousjphone devices [--adb PATH]
//	  List devices seen by adb.
//	yousjphone status [--gateway http://127.0.0.1:18778]
//	  Show daemon status (device, virtual display, pending approvals).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/yousj666/yousj-phone/internal/adb"
	"github.com/yousj666/yousj-phone/internal/gateway"
	mcpserver "github.com/yousj666/yousj-phone/internal/mcp"
	"github.com/yousj666/yousj-phone/internal/scrcpy"
)

const (
	defaultGatewayPort = 18778
	defaultGatewayURL  = "http://127.0.0.1:18778"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "daemon":
		err = runDaemon(os.Args[2:])
	case "mcp":
		err = runMCP(os.Args[2:])
	case "approve":
		err = runApproval(os.Args[2:], "approve")
	case "deny":
		err = runApproval(os.Args[2:], "deny")
	case "devices":
		err = runDevices(os.Args[2:])
	case "status":
		err = runStatus(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "yousjphone:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`yousjphone — let AI use your Android phone, with you in the loop.

Usage:
  yousjphone daemon [--serial S] [--adb PATH] [--port 18778] [--width 1080 --height 2400 --dpi 240]
  yousjphone mcp [--serial S] [--adb PATH] [--port 18778]
  yousjphone approve <id> [--gateway URL]
  yousjphone deny <id> [--gateway URL]
  yousjphone devices [--adb PATH]
  yousjphone status [--gateway URL]

Environment:
  YOUSJPHONE_ADB        path to the adb binary (default: adb on PATH)
  YOUSJPHONE_COMPANION  host:port of an already-forwarded companion App
`)
}

func adbBin() string {
	if v := os.Getenv("YOUSJPHONE_ADB"); v != "" {
		return v
	}
	return "adb"
}

func newEngine(serial string) (*gateway.Engine, error) {
	a := adb.New(adbBin(), serial)
	eng, err := gateway.NewEngine(a, "")
	if err != nil {
		return nil, err
	}
	if v := os.Getenv("YOUSJPHONE_COMPANION"); v != "" {
		eng.CompanionAddr = v
	}
	return eng, nil
}

func runDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	serial := fs.String("serial", "", "device serial (default: first device)")
	port := fs.Int("port", defaultGatewayPort, "approval gateway port on 127.0.0.1")
	width := fs.Int("width", 1080, "virtual display width")
	height := fs.Int("height", 2400, "virtual display height")
	dpi := fs.Int("dpi", 240, "virtual display dpi")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	eng, err := newEngine(*serial)
	if err != nil {
		return err
	}
	defer eng.Close()

	if err := eng.CheckDevice(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v (continuing; connect a phone and restart)\n", err)
	} else {
		fmt.Printf("device %s connected\n", eng.Serial)
		if _, err := eng.InitVirtualDisplay(ctx, scrcpy.DisplaySpec{Width: *width, Height: *height, DPI: *dpi}); err != nil {
			fmt.Fprintf(os.Stderr, "warning: virtual display not created: %v (main display will be used)\n", err)
		} else {
			fmt.Printf("virtual display %d (%dx%d/%d) ready — AI works there, your main screen is untouched\n",
				eng.VirtualDisplay().ID, *width, *height, *dpi)
		}
	}
	fmt.Printf("run dir: %s\n", eng.History.Dir)
	fmt.Printf("approval gateway: http://127.0.0.1:%d/approve/:id  /deny/:id  /status\n", *port)

	errCh := make(chan error, 1)
	go func() {
		errCh <- eng.ServeHTTP(fmt.Sprintf("127.0.0.1:%d", *port))
	}()
	select {
	case <-ctx.Done():
		fmt.Println("\nshutting down…")
		return nil
	case err := <-errCh:
		return fmt.Errorf("gateway http: %w", err)
	}
}

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	serial := fs.String("serial", "", "device serial (default: first device)")
	port := fs.Int("port", defaultGatewayPort, "approval gateway port on 127.0.0.1 (same process, same engine — approvals made here are approved here)")
	width := fs.Int("width", 1080, "virtual display width")
	height := fs.Int("height", 2400, "virtual display height")
	dpi := fs.Int("dpi", 240, "virtual display dpi")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	eng, err := newEngine(*serial)
	if err != nil {
		return err
	}
	defer eng.Close()
	if err := eng.CheckDevice(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v (tools will fail until a device is connected)\n", err)
	} else if _, err := eng.InitVirtualDisplay(ctx, scrcpy.DisplaySpec{Width: *width, Height: *height, DPI: *dpi}); err != nil {
		fmt.Fprintf(os.Stderr, "warning: virtual display not created: %v (main display will be used)\n", err)
	}
	// The approval gateway MUST live in this process: the approval center
	// belongs to this Engine, so `yousjphone approve <id>` (or the HTTP
	// POST) has to reach this process to execute the held action. A separate
	// daemon process could never approve actions held here.
	go func() {
		if err := eng.ServeHTTP(fmt.Sprintf("127.0.0.1:%d", *port)); err != nil {
			fmt.Fprintf(os.Stderr, "approval gateway: %v\n", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "yousjphone mcp: approval gateway on http://127.0.0.1:%d\n", *port)
	return mcpserver.New(eng).Run(ctx)
}

func runApproval(args []string, action string) error {
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	gw := fs.String("gateway", defaultGatewayURL, "gateway base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: yousjphone %s <approval-id>", action)
	}
	id := fs.Arg(0)
	url := strings.TrimSuffix(*gw, "/") + "/" + action + "/" + id
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var pretty any
	if json.Unmarshal(body, &pretty) == nil {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(pretty)
	}
	fmt.Println(string(body))
	return nil
}

func runDevices(args []string) error {
	fs := flag.NewFlagSet("devices", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	a := adb.New(adbBin(), "")
	devs, err := a.Devices(ctx)
	if err != nil {
		return err
	}
	if len(devs) == 0 {
		fmt.Println("no devices connected")
		return nil
	}
	for _, d := range devs {
		fmt.Printf("%s\t%s\tmodel=%s product=%s\n", d.Serial, d.State, d.Model, d.Product)
	}
	return nil
}

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	gw := fs.String("gateway", defaultGatewayURL, "gateway base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	url := strings.TrimSuffix(*gw, "/") + "/status"
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var pretty any
	if json.Unmarshal(body, &pretty) == nil {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(pretty)
	}
	fmt.Println(string(body))
	return nil
}
