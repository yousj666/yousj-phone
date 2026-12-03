// Package mcp exposes the gateway as an MCP server over stdio using the
// official MCP Go SDK (github.com/modelcontextprotocol/go-sdk v1.8.0).
//
// Six tools, matching the P0 scope: observe, tap, swipe, type, key, launch.
// A tap that hits a submit action does NOT execute: it returns
// approval_pending with an approval_id, and the action only runs after the
// user approves it via the gateway (HTTP POST /approve/:id or the CLI).
// Nothing in the tool parameters can bypass that.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/yousj666/yousj-phone/internal/gateway"
)

// Server wraps the MCP server bound to an Engine.
type Server struct {
	Engine *gateway.Engine
	srv    *mcp.Server
}

// New builds the MCP server and registers the six tools.
func New(eng *gateway.Engine) *Server {
	s := &Server{Engine: eng}
	srv := mcp.NewServer(&mcp.Implementation{Name: "yousjphone", Version: "0.1.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "observe",
		Description: "Read the current phone screen: accessibility tree text and a screenshot path. Call this before acting and after every action.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ObserveOut, error) {
		res, err := eng.Observe(ctx)
		if err != nil {
			return nil, ObserveOut{}, err
		}
		return nil, ObserveOut{DisplayID: res.DisplayID, Nodes: res.Nodes, Text: res.Text, Summary: res.Summary, Screenshot: res.Screenshot}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "tap",
		Description: "Tap the screen at physical pixels (x, y) on the active display. Tapping a submit button (pay, order, send, delete, post, …) does NOT execute immediately: it returns approval_pending and waits for the user to approve.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in TapIn) (*mcp.CallToolResult, ActionOut, error) {
		res, err := eng.Tap(ctx, in.X, in.Y)
		if err != nil {
			return nil, ActionOut{}, err
		}
		return nil, toActionOut(res), nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "swipe",
		Description: "Swipe from (x1, y1) to (x2, y2) on the active display. durationMs defaults to 300.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in SwipeIn) (*mcp.CallToolResult, ActionOut, error) {
		res, err := eng.Swipe(ctx, in.X1, in.Y1, in.X2, in.Y2, in.DurationMs)
		if err != nil {
			return nil, ActionOut{}, err
		}
		return nil, toActionOut(res), nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "type",
		Description: "Type text into the focused field. Chinese text goes through the companion App; without it only ASCII can be typed.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in TypeIn) (*mcp.CallToolResult, ActionOut, error) {
		res, err := eng.Type(ctx, in.Text)
		if err != nil {
			return nil, ActionOut{}, err
		}
		return nil, toActionOut(res), nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "key",
		Description: "Press a key: BACK, HOME, ENTER, TAB, DEL, MENU, POWER, VOLUME_UP, VOLUME_DOWN, APP_SWITCH, SEARCH, or a numeric Android keycode.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in KeyIn) (*mcp.CallToolResult, ActionOut, error) {
		res, err := eng.Key(ctx, in.Key)
		if err != nil {
			return nil, ActionOut{}, err
		}
		return nil, toActionOut(res), nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "launch",
		Description: "Launch an app by its Android package name (e.g. com.tencent.mm).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in LaunchIn) (*mcp.CallToolResult, ActionOut, error) {
		res, err := eng.Launch(ctx, in.Package)
		if err != nil {
			return nil, ActionOut{}, err
		}
		return nil, toActionOut(res), nil
	})

	s.srv = srv
	return s
}

// Tool input shapes (the SDK derives the JSON Schemas from these structs).

type TapIn struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type SwipeIn struct {
	X1         int `json:"x1"`
	Y1         int `json:"y1"`
	X2         int `json:"x2"`
	Y2         int `json:"y2"`
	DurationMs int `json:"duration_ms,omitempty"`
}

type TypeIn struct {
	Text string `json:"text"`
}

type KeyIn struct {
	Key string `json:"key"`
}

type LaunchIn struct {
	Package string `json:"package"`
}

// Tool output shapes.

type ObserveOut struct {
	DisplayID  int    `json:"display_id"`
	Nodes      int    `json:"nodes"`
	Text       string `json:"text"`
	Summary    string `json:"summary"`
	Screenshot string `json:"screenshot,omitempty"`
}

type ActionOut struct {
	Status     string `json:"status"`
	ApprovalID string `json:"approval_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Message    string `json:"message,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
	DisplayID  int    `json:"display_id,omitempty"`
}

func toActionOut(r gateway.ActionResult) ActionOut {
	return ActionOut{Status: r.Status, ApprovalID: r.ApprovalID, Reason: r.Reason, Message: r.Message, Screenshot: r.Screenshot, DisplayID: r.DisplayID}
}

// Run serves the MCP server on stdio until the client disconnects.
func (s *Server) Run(ctx context.Context) error {
	return s.srv.Run(ctx, &mcp.StdioTransport{})
}

// ListTools returns the registered tool names (used by tests).
func (s *Server) ListTools() []string {
	return []string{"observe", "tap", "swipe", "type", "key", "launch"}
}

// MarshalJSON helper kept for debugging: render an ActionOut as JSON text.
func MarshalOut(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(raw)
}
