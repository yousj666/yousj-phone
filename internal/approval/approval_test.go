package approval

import (
	"errors"
	"testing"
	"time"
)

func TestCreateApproveSingleUse(t *testing.T) {
	c := NewCenter(0)
	r, err := c.Create("dev1", "tap", map[string]any{"x": 540, "y": 1850}, "付款 ¥99.00", 540, 1850, "submit")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusPending {
		t.Fatalf("want pending, got %s", r.Status)
	}
	if !c.IsBusy("dev1") {
		t.Fatal("device should be busy while approval is pending")
	}
	got, err := c.Approve(r.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusApproved {
		t.Fatalf("want approved, got %s", got.Status)
	}
	if c.IsBusy("dev1") {
		t.Fatal("device should be free after approval")
	}
	// Single-use: a second approve must fail.
	if _, err := c.Approve(r.ID, nil); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second approve: want ErrNotPending, got %v", err)
	}
	if _, err := c.Deny(r.ID); !errors.Is(err, ErrNotPending) {
		t.Fatalf("deny after approve: want ErrNotPending, got %v", err)
	}
}

func TestDenySingleUse(t *testing.T) {
	c := NewCenter(0)
	r, _ := c.Create("dev1", "tap", map[string]any{"x": 1, "y": 2}, "删除", 1, 2, "submit")
	if _, err := c.Deny(r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Deny(r.ID); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second deny: want ErrNotPending, got %v", err)
	}
}

func TestOnePendingPerDevice(t *testing.T) {
	c := NewCenter(0)
	if _, err := c.Create("dev1", "tap", nil, "付款", 0, 0, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create("dev1", "tap", nil, "付款", 0, 0, "x"); err == nil {
		t.Fatal("want error creating a second pending approval for the same device")
	}
	// A different device is fine.
	if _, err := c.Create("dev2", "tap", nil, "付款", 0, 0, "x"); err != nil {
		t.Fatal(err)
	}
}

func TestTimeoutDefaultsToDeny(t *testing.T) {
	c := NewCenter(50 * time.Millisecond)
	r, err := c.Create("dev1", "tap", nil, "付款", 0, 0, "x")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	c.ExpireOld()
	got, ok := c.Get(r.ID)
	if !ok || got.Status != StatusExpired {
		t.Fatalf("want expired, got %+v (ok=%v)", got, ok)
	}
	if c.IsBusy("dev1") {
		t.Fatal("device should be free after expiry")
	}
	// Approving an expired request must fail: the default is deny.
	if _, err := c.Approve(r.ID, nil); !errors.Is(err, ErrNotPending) {
		t.Fatalf("approve expired: want ErrNotPending, got %v", err)
	}
}

func TestVerifyFailureGoesStale(t *testing.T) {
	c := NewCenter(0)
	r, _ := c.Create("dev1", "tap", map[string]any{"x": 540, "y": 1850}, "付款 ¥99.00", 540, 1850, "submit")
	verify := func(req *Request) error {
		return errors.New("button text changed: now \"取消\"")
	}
	if _, err := c.Approve(r.ID, verify); err == nil {
		t.Fatal("want error when verification fails")
	}
	got, _ := c.Get(r.ID)
	if got.Status != StatusStale {
		t.Fatalf("want stale, got %s", got.Status)
	}
	if c.IsBusy("dev1") {
		t.Fatal("device should be free after stale")
	}
	// Stale is terminal: never executable afterwards.
	if _, err := c.Approve(r.ID, nil); !errors.Is(err, ErrNotPending) {
		t.Fatalf("approve stale: want ErrNotPending, got %v", err)
	}
}

func TestUnknownID(t *testing.T) {
	c := NewCenter(0)
	if _, err := c.Approve("nope", nil); err == nil {
		t.Fatal("want error for unknown id")
	}
	if _, err := c.Deny("nope"); err == nil {
		t.Fatal("want error for unknown id")
	}
}

func TestPendingListsOnlyPending(t *testing.T) {
	c := NewCenter(0)
	r1, _ := c.Create("dev1", "tap", nil, "付款", 0, 0, "x")
	r2, _ := c.Create("dev2", "tap", nil, "删除", 0, 0, "x")
	if _, err := c.Deny(r2.ID); err != nil {
		t.Fatal(err)
	}
	pending := c.Pending()
	if len(pending) != 1 || pending[0].ID != r1.ID {
		t.Fatalf("want only r1 pending, got %v", pending)
	}
}
