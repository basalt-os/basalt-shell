package shell

import "testing"

func TestLastUnlock(t *testing.T) {
	c := &Core{}
	if !c.LastUnlock().IsZero() {
		t.Fatal("no unlock yet")
	}
	c.SetUILocked(false)
	if !c.LastUnlock().IsZero() {
		t.Fatal("unlocked without a lock is not an unlock")
	}
	c.SetUILocked(true)
	c.SetUILocked(false)
	if c.LastUnlock().IsZero() {
		t.Fatal("the unlock is recorded")
	}
}
