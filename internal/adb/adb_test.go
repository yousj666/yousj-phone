package adb

import (
	"context"
	"errors"
	"testing"
)

func TestDevicesParsing(t *testing.T) {
	c := &Client{Bin: "adb", Run: func(ctx context.Context, args ...string) ([]byte, error) {
		return []byte("List of devices attached\nemulator-5554\tdevice product:sdk model:Xiaomi_17_Pro device:aurora transport_id:1\n1234abcd\toffline\n"), nil
	}}
	devs, err := c.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("want 2 devices, got %d", len(devs))
	}
	if devs[0].Serial != "emulator-5554" || devs[0].State != "device" || devs[0].Model != "Xiaomi_17_Pro" {
		t.Fatalf("bad device[0]: %+v", devs[0])
	}
	if devs[1].State != "offline" {
		t.Fatalf("bad device[1]: %+v", devs[1])
	}
}

func TestInputTextRejectsNonASCII(t *testing.T) {
	c := &Client{Bin: "adb", Run: func(ctx context.Context, args ...string) ([]byte, error) {
		return nil, errors.New("must not be called")
	}}
	if err := c.InputText(context.Background(), "你好"); err == nil {
		t.Fatal("want error for Chinese text, got nil")
	}
}

func TestInputTextEscapes(t *testing.T) {
	var got string
	c := &Client{Bin: "adb", Run: func(ctx context.Context, args ...string) ([]byte, error) {
		got = args[len(args)-1]
		return []byte("ok"), nil
	}}
	if err := c.InputText(context.Background(), "hi there 100%"); err != nil {
		t.Fatal(err)
	}
	if got != "input text hi%sthere%s100%25" {
		t.Fatalf("unexpected shell cmd: %q", got)
	}
}
