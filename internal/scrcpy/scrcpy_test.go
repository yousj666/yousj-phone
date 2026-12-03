package scrcpy

import (
	"strings"
	"testing"
)

func TestNewDisplayArg(t *testing.T) {
	if got := (DisplaySpec{Width: 1080, Height: 2400, DPI: 240}).NewDisplayArg(); got != "1080x2400/240" {
		t.Fatalf("got %q", got)
	}
	if got := (DisplaySpec{Width: 1080, Height: 2400}).NewDisplayArg(); got != "1080x2400" {
		t.Fatalf("got %q", got)
	}
}

func TestServerArgsPinnedVersionAndLayout(t *testing.T) {
	args := ServerArgs(DisplaySpec{Width: 1080, Height: 2400, DPI: 240})
	if args[0] != Version {
		t.Fatalf("first arg must be version %s, got %s", Version, args[0])
	}
	// scrcpy 5.0.1 takes key=value pairs after the version (Options.parse).
	seen := map[string]bool{}
	for _, a := range args[1:] {
		if !strings.Contains(a, "=") {
			t.Fatalf("arg %q is not a key=value pair", a)
		}
		k := strings.SplitN(a, "=", 2)[0]
		if seen[k] {
			t.Fatalf("duplicate key %q", k)
		}
		seen[k] = true
	}
	if got := args[len(args)-1]; got != "new_display=1080x2400/240" {
		t.Fatalf("last arg must be new_display, got %q", got)
	}
	for _, want := range []string{"video=true", "control=true", "tunnel_forward=true", "cleanup=true", "audio=false"} {
		found := false
		for _, a := range args {
			if a == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing arg %q", want)
		}
	}
	if !strings.Contains(ArgsString(DisplaySpec{Width: 1080, Height: 2400, DPI: 240}), "com.genymobile.scrcpy.Server") {
		t.Fatal("args string missing server class")
	}
}
