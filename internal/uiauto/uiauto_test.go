package uiauto

import "testing"

const sampleXML = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" text="" resource-id="" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]" clickable="false" enabled="true" focusable="false" checkable="false" checked="false" scrollable="false" password="false">
    <node index="0" text="微信支付" resource-id="com.tencent.mm:id/title" class="android.widget.TextView" bounds="[100,200][400,280]" clickable="false" enabled="true" focusable="false" checkable="false" checked="false" scrollable="false" password="false" />
    <node index="1" text="付款 ¥99.00" resource-id="com.tencent.mm:id/pay" class="android.widget.Button" bounds="[440,1800][640,1900]" clickable="true" enabled="true" focusable="true" checkable="false" checked="false" scrollable="false" password="false" />
    <node index="2" text="取消" resource-id="com.tencent.mm:id/cancel" class="android.widget.Button" bounds="[440,1950][640,2050]" clickable="true" enabled="true" focusable="true" checkable="false" checked="false" scrollable="false" password="false" />
  </node>
</hierarchy>`

func TestParseSample(t *testing.T) {
	root, err := Parse([]byte(sampleXML))
	if err != nil {
		t.Fatal(err)
	}
	nodes := root.Flatten()
	if len(nodes) != 4 {
		t.Fatalf("want 4 nodes, got %d", len(nodes))
	}
	pay := root.FindByText("付款")
	if len(pay) != 1 {
		t.Fatalf("want 1 pay node, got %d", len(pay))
	}
	if pay[0].ResourceID != "com.tencent.mm:id/pay" || !pay[0].Clickable {
		t.Fatalf("bad pay node: %+v", pay[0])
	}
	cx, cy := pay[0].Bounds.Center()
	if cx != 540 || cy != 1850 {
		t.Fatalf("want center (540,1850), got (%d,%d)", cx, cy)
	}
	if got := root.AllText(); got == "" {
		t.Fatal("AllText empty")
	}
}

func TestNodeAt(t *testing.T) {
	root, err := Parse([]byte(sampleXML))
	if err != nil {
		t.Fatal(err)
	}
	// Point inside the pay button: deepest clickable node wins.
	n := root.NodeAt(540, 1850)
	if n == nil || n.Text != "付款 ¥99.00" {
		t.Fatalf("want pay node at (540,1850), got %+v", n)
	}
	// Point inside the cancel button.
	n = root.NodeAt(500, 2000)
	if n == nil || n.Text != "取消" {
		t.Fatalf("want cancel node at (500,2000), got %+v", n)
	}
	// Point outside every node.
	if n := root.NodeAt(1070, 2390); n == nil || n.Class != "android.widget.FrameLayout" {
		t.Fatalf("want frame layout at (1070,2390), got %+v", n)
	}
}

func TestParseBadBounds(t *testing.T) {
	bad := `<hierarchy rotation="0"><node index="0" text="x" class="android.view.View" bounds="nonsense" /></hierarchy>`
	if _, err := Parse([]byte(bad)); err == nil {
		t.Fatal("want error for bad bounds, got nil")
	}
}

func TestParseMalformedXML(t *testing.T) {
	if _, err := Parse([]byte(`<hierarchy><node`)); err == nil {
		t.Fatal("want error for malformed XML, got nil")
	}
}

func TestEmptyHierarchy(t *testing.T) {
	root, err := Parse([]byte(`<hierarchy rotation="0"></hierarchy>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(root.Flatten()) != 0 {
		t.Fatal("want no nodes")
	}
}
