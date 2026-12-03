// Package scrcpy manages the official scrcpy server jar on the phone.
//
// Pinned version: scrcpy 5.0.1 (latest release as of 2026-12-03).
// The server jar is downloaded from the official GitHub release, verified by
// SHA-256, pushed to /data/local/tmp/ and started with the `new_display`
// argument so the AI gets a hidden virtual display (Android 13+).
// Server and client protocol versions must match — upgrade only deliberately.
package scrcpy

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/yousj666/yousj-phone/internal/adb"
)

// Pinned release. Bump only together with the client-side argument list.
const (
	Version       = "5.0.1"
	ServerFile    = "scrcpy-server-v5.0.1"
	ServerSHA256  = "764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536"
	TarballURL    = "https://github.com/Genymobile/scrcpy/releases/download/v5.0.1/scrcpy-linux-x86_64-v5.0.1.tar.gz"
	TarballSHA256 = "9f969d30cc574816077edecda65719c1c70b0aee1df1ba5fa00779ac07b8fd6e"
	// RemotePath is where the server jar lives on the phone.
	RemotePath = "/data/local/tmp/scrcpy-server.jar"
	// ServerClass is the server entry point run via app_process.
	ServerClass = "com.genymobile.scrcpy.Server"
)

// DisplaySpec describes the virtual display to create.
type DisplaySpec struct {
	Width  int // e.g. 1080
	Height int // e.g. 2400
	DPI    int // e.g. 240; 0 = let the device decide
}

// NewDisplayArg renders the scrcpy `new_display` value:
// "1080x2400/240" or "1080x2400". (Verified against Options.parseNewDisplay
// in scrcpy 5.0.1: only "<WxH>/<dpi>", "<WxH>" or "/<dpi>" — no flags.)
func (s DisplaySpec) NewDisplayArg() string {
	a := fmt.Sprintf("%dx%d", s.Width, s.Height)
	if s.DPI > 0 {
		a += fmt.Sprintf("/%d", s.DPI)
	}
	return a
}

// ServerArgs builds the argument list for
// `app_process / com.genymobile.scrcpy.Server ...` for scrcpy 5.0.1.
//
// Verified against Options.parse in scrcpy 5.0.1 (server/src/main/java/
// com/genymobile/scrcpy/Options.java): args[0] is the client version string,
// every following argument is a `key=value` pair — the old positional format
// is gone. Unknown keys throw, so only keys from that switch are used.
//
// P0 choices: video on (low bitrate; nobody consumes the H.264 stream yet —
// the server blocks on accept until a video client connects), control on,
// tunnel_forward on (client connects via `adb forward`), cleanup on so the
// server removes itself when the socket closes.
func ServerArgs(spec DisplaySpec) []string {
	return []string{
		Version, // client version, must equal the server's BuildConfig.VERSION_NAME
		"log_level=info",
		"video=true",
		"audio=false",
		"video_source=display",
		"max_size=1024",
		"video_bit_rate=2000000", // 2 Mbps; P0 is screenshots, not streaming
		"max_fps=30",
		"tunnel_forward=true",
		"control=true",
		"display_id=-1", // unused with new_display
		"send_frame_meta=true",
		"send_device_meta=true",
		"send_dummy_byte=false",
		"clipboard_autosync=false", // P0 off; clipboard is handled explicitly
		"downsize_on_error=true",
		"cleanup=true",
		"power_off_on_close=false",
		"new_display=" + spec.NewDisplayArg(),
	}
}

// LocalJarPath returns the bundled server jar path inside the repo checkout.
func LocalJarPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Repo layout: <root>/third_party/scrcpy-server/scrcpy-server-v5.0.1.
	// When running from the repo, walk up from the binary looking for it.
	dir := filepath.Dir(exe)
	for i := 0; i < 6; i++ {
		p := filepath.Join(dir, "third_party", "scrcpy-server", ServerFile)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("bundled %s not found (run scripts/fetch-scrcpy-server.sh)", ServerFile)
}

// Push uploads the server jar to the phone.
func Push(ctx context.Context, a *adb.Client, localJar string) error {
	if _, err := os.Stat(localJar); err != nil {
		return fmt.Errorf("scrcpy server jar %s: %w", localJar, err)
	}
	return a.Push(ctx, localJar, RemotePath)
}

// Server is a running scrcpy server process on the phone.
type Server struct {
	cmd  *exec.Cmd
	spec DisplaySpec
}

// Start launches the scrcpy server on the phone via
// `adb shell CLASSPATH=<jar> app_process / <class> <args...>`. The process is
// started in the background; the caller keeps the handle to stop it. The
// server creates the virtual display itself (new_display) and then waits for
// a video/control client on its abstract socket.
func Start(ctx context.Context, adbBin, serial string, spec DisplaySpec) (*Server, error) {
	args := []string{"shell", "CLASSPATH=" + RemotePath, "app_process", "/", ServerClass}
	args = append(args, ServerArgs(spec)...)
	if serial != "" {
		args = append([]string{"-s", serial}, args...)
	}
	cmd := exec.CommandContext(ctx, adbBin, args...)
	// Server logs go nowhere in P0; a failing server exits quickly and
	// CreateVirtual notices via dumpsys (no new display appears).
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start scrcpy server: %w", err)
	}
	return &Server{cmd: cmd, spec: spec}, nil
}

// Stop kills the local adb shell process that runs the server. The server on
// the phone exits when its stdin/stdout closes (cleanup=true).
func (s *Server) Stop() error {
	if s.cmd == nil || s.cmd.Process == nil {
		return nil
	}
	// Give it a moment to exit cleanly, then force-kill.
	done := make(chan struct{})
	go func() { _ = s.cmd.Wait(); close(done) }()
	_ = s.cmd.Process.Signal(os.Interrupt)
	select {
	case <-done:
		return nil
	case <-time.After(2 * time.Second):
		_ = s.cmd.Process.Kill()
		<-done
		return nil
	}
}

// Spec returns the display spec this server was started with.
func (s *Server) Spec() DisplaySpec { return s.spec }

// ArgsString renders the full shell command (for logging/debugging only).
func ArgsString(spec DisplaySpec) string {
	return "CLASSPATH=" + RemotePath + " app_process / " + ServerClass + " " +
		strings.Join(ServerArgs(spec), " ")
}
