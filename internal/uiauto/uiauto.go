// Package uiauto parses `uiautomator dump` XML into a node tree and maps
// coordinates to the target display's physical pixels.
//
// Coordinates in the dump are already in the target display's physical pixel
// space, so no scaling is needed as long as the dump was taken for the right
// display. (P0 limitation: `uiautomator dump` always dumps the *focused*
// display; on a phone with a virtual display the dump follows focus. The
// companion App's `tree` command is the P1 fix — see internal/companion.)
package uiauto

import (
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yousj666/yousj-phone/internal/adb"
)

// Rect is a pixel rectangle in display coordinates: [x1,y1][x2,y2].
type Rect struct {
	X1, Y1, X2, Y2 int
}

// Center returns the rect's center point.
func (r Rect) Center() (int, int) { return (r.X1 + r.X2) / 2, (r.Y1 + r.Y2) / 2 }

// Contains reports whether (x,y) lies inside the rect.
func (r Rect) Contains(x, y int) bool {
	return x >= r.X1 && x <= r.X2 && y >= r.Y1 && y <= r.Y2
}

func (r Rect) String() string { return fmt.Sprintf("[%d,%d][%d,%d]", r.X1, r.Y1, r.X2, r.Y2) }

var boundsRe = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

func parseBounds(s string) (Rect, error) {
	m := boundsRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Rect{}, fmt.Errorf("bad bounds %q", s)
	}
	v := make([]int, 4)
	for i := 0; i < 4; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Rect{}, err
		}
		v[i] = n
	}
	return Rect{X1: v[0], Y1: v[1], X2: v[2], Y2: v[3]}, nil
}

// Node is one element of the accessibility tree.
type Node struct {
	Text        string
	ResourceID  string
	Class       string
	ContentDesc string
	Bounds      Rect
	Clickable   bool
	Enabled     bool
	Focusable   bool
	Checkable   bool
	Checked     bool
	Scrollable  bool
	Password    bool
	Children    []*Node
}

// xmlNode mirrors the raw <node> element of a uiautomator dump.
type xmlNode struct {
	XMLName     xml.Name  `xml:"node"`
	Index       int       `xml:"index,attr"`
	Text        string    `xml:"text,attr"`
	ResourceID  string    `xml:"resource-id,attr"`
	Class       string    `xml:"class,attr"`
	ContentDesc string    `xml:"content-desc,attr"`
	Bounds      string    `xml:"bounds,attr"`
	Clickable   string    `xml:"clickable,attr"`
	Enabled     string    `xml:"enabled,attr"`
	Focusable   string    `xml:"focusable,attr"`
	Checkable   string    `xml:"checkable,attr"`
	Checked     string    `xml:"checked,attr"`
	Scrollable  string    `xml:"scrollable,attr"`
	Password    string    `xml:"password,attr"`
	Children    []xmlNode `xml:"node"`
}

type xmlHierarchy struct {
	XMLName  xml.Name  `xml:"hierarchy"`
	Rotation int       `xml:"rotation,attr"`
	Nodes    []xmlNode `xml:"node"`
}

func toNode(x xmlNode) (*Node, error) {
	b, err := parseBounds(x.Bounds)
	if err != nil {
		return nil, err
	}
	n := &Node{
		Text:        x.Text,
		ResourceID:  x.ResourceID,
		Class:       x.Class,
		ContentDesc: x.ContentDesc,
		Bounds:      b,
		Clickable:   x.Clickable == "true",
		Enabled:     x.Enabled == "true",
		Focusable:   x.Focusable == "true",
		Checkable:   x.Checkable == "true",
		Checked:     x.Checked == "true",
		Scrollable:  x.Scrollable == "true",
		Password:    x.Password == "true",
	}
	for _, c := range x.Children {
		cc, err := toNode(c)
		if err != nil {
			return nil, err
		}
		n.Children = append(n.Children, cc)
	}
	return n, nil
}

// Parse parses a full uiautomator dump document. The returned root is a
// synthetic node whose children are the hierarchy's top-level nodes.
func Parse(data []byte) (*Node, error) {
	data = []byte(strings.TrimSpace(string(data)))
	var h xmlHierarchy
	if err := xml.Unmarshal(data, &h); err != nil {
		return nil, fmt.Errorf("uiautomator xml: %w", err)
	}
	root := &Node{Class: "hierarchy", Enabled: true}
	for _, x := range h.Nodes {
		n, err := toNode(x)
		if err != nil {
			return nil, err
		}
		root.Children = append(root.Children, n)
	}
	return root, nil
}

// Dump runs `uiautomator dump` on the device and parses the result.
func Dump(ctx context.Context, a *adb.Client) (*Node, error) {
	raw, err := a.UIAutomatorDump(ctx)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Flatten returns all nodes in depth-first order (excluding the synthetic root).
func (n *Node) Flatten() []*Node {
	var out []*Node
	var walk func(*Node)
	walk = func(x *Node) {
		for _, c := range x.Children {
			out = append(out, c)
			walk(c)
		}
	}
	walk(n)
	return out
}

// AllText concatenates the text (and content-desc) of every node, one per line.
// Used for screen-wide keyword/amount scans by the policy engine.
func (n *Node) AllText() string {
	var sb strings.Builder
	for _, x := range n.Flatten() {
		if x.Text != "" {
			sb.WriteString(x.Text)
			sb.WriteString("\n")
		}
		if x.ContentDesc != "" {
			sb.WriteString(x.ContentDesc)
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// FindByText returns nodes whose text or content-desc contains substr.
func (n *Node) FindByText(substr string) []*Node {
	var out []*Node
	for _, x := range n.Flatten() {
		if strings.Contains(x.Text, substr) || strings.Contains(x.ContentDesc, substr) {
			out = append(out, x)
		}
	}
	return out
}

// NodeAt returns the deepest clickable node containing (x,y), or the deepest
// node containing the point when nothing clickable matches. Nil if none.
func (n *Node) NodeAt(x, y int) *Node {
	var best *Node
	var bestClickable *Node
	var walk func(*Node)
	walk = func(node *Node) {
		for _, c := range node.Children {
			if c.Bounds.Contains(x, y) {
				best = c
				if c.Clickable {
					bestClickable = c
				}
				walk(c)
			}
		}
	}
	walk(n)
	if bestClickable != nil {
		return bestClickable
	}
	return best
}

// Summary renders a compact text outline of the tree for the agent.
func (n *Node) Summary() string {
	var sb strings.Builder
	var walk func(*Node, int)
	walk = func(node *Node, depth int) {
		for _, c := range node.Children {
			label := c.Text
			if label == "" {
				label = c.ContentDesc
			}
			if label == "" {
				label = c.Class
			}
			fmt.Fprintf(&sb, "%s- %s %s clickable=%v id=%s\n",
				strings.Repeat("  ", depth), label, c.Bounds, c.Clickable, c.ResourceID)
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return sb.String()
}
