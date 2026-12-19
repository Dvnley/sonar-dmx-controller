package controller

import (
	"testing"
	"time"
)

func TestLockedSpotsIgnoreTheShow(t *testing.T) {
	c, err := New("", &fakeNet{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	const spot = 1 // wash 0, spots 1 (DMX 1), spider 2
	if c.cfg.Fixtures[spot].Profile != "gobo-spot-11ch" {
		t.Fatalf("fixture 1 is %s", c.cfg.Fixtures[spot].Profile)
	}
	if err := c.SetAim([]int{spot}, 0.2, 0.8); err != nil {
		t.Fatal(err)
	}
	c.Frames()
	if err := c.SetLock([]int{spot}, true); err != nil {
		t.Fatal(err)
	}
	if got := c.State().Show.Locked; len(got) != 1 || got[0] != spot {
		t.Fatalf("locked %v", got)
	}
	pan, tilt, dim := byte(51), byte(204), byte(255) // ch1 is up/down, ch3 left/right
	check := func(what string) {
		t.Helper()
		f := c.Frames()[0]
		if f[2] != pan || f[0] != tilt || f[5] != dim {
			t.Fatalf("%s: spot pan %d tilt %d dim %d, want %d %d %d", what, f[2], f[0], f[5], pan, tilt, dim)
		}
	}
	check("locked")

	// movement for everything leaves the spot alone; only lights that can't
	// move are left, so it says why
	if err := c.StartMovement(nil, MoveRun{Pattern: "circle", Speed: 100, Size: 100}); err == nil {
		t.Fatal("movement started on a locked spot")
	}
	// every ready-made look, Auto's included, passes it by
	c.addShowLooks()
	for _, m := range c.State().Moods {
		if err := c.PlayMood(m.ID, 0); err != nil {
			t.Fatal(err)
		}
		now = now.Add(700 * time.Millisecond)
		check("look " + m.Name)
	}
	c.SetMaster(30)
	check("master")
	c.SetStrobe(10)
	for k := 0; k < 4; k++ {
		now = now.Add(26 * time.Millisecond)
		check("strobe")
	}
	c.SetStrobe(0)
	c.SetFlash(true, nil)
	check("flash")
	c.SetFlash(false, nil)

	// its own controls still work
	if err := c.SetAim(nil, 0.5, 0.5); err != nil {
		t.Fatal(err)
	}
	pan, tilt = 128, 128
	check("aimed by hand")

	on := true
	c.SetBlackout(&on)
	if f := c.Frames()[0]; f[5] != 0 {
		t.Fatalf("blackout left the spot at %d", f[5])
	}
	off := false
	c.SetBlackout(&off)

	if err := c.SetLock([]int{spot}, false); err != nil {
		t.Fatal(err)
	}
	if err := c.StartMovement(nil, MoveRun{Pattern: "circle", Speed: 100, Size: 100}); err != nil {
		t.Fatalf("unlocked spot can't move: %v", err)
	}
}

func TestLockKeepsWhatIsShowing(t *testing.T) {
	c, err := New("", &fakeNet{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	c.SetMaster(50)
	before := c.Frames()[0]
	if err := c.SetLock([]int{0}, true); err != nil { // the wash, blue at half
		t.Fatal(err)
	}
	c.SetMaster(100)
	after := c.Frames()[0]
	if before[16+2] != after[16+2] || after[16+2] == 0 {
		t.Fatalf("wash blue %d before locking, %d after", before[18], after[18])
	}
	// a new patch forgets the locks
	if err := c.SetupRig(); err != nil {
		t.Fatal(err)
	}
	if len(c.State().Show.Locked) != 0 {
		t.Fatal("locks kept after a new patch")
	}
}

func TestLockedColorStays(t *testing.T) {
	c, err := New("", &fakeNet{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	if err := c.SetHit(true, "pink", nil, true); err != nil {
		t.Fatal(err)
	}
	if s := c.State().Tools; s.HitColor != "pink" || s.HitLocked != "pink" {
		t.Fatalf("tools %+v", s)
	}
	pink := func(what string) {
		t.Helper()
		f := c.Frames()[0]
		if f[16] != 255 || f[17] != 0 || f[18] != 150 { // wash at 17: R G B
			t.Fatalf("%s: wash %v, want pink", what, f[16:19])
		}
	}
	now = now.Add(time.Minute) // past the 30 s safety release of a plain hold
	pink("a minute later")
	c.addShowLooks()
	if err := c.PlayMood(c.State().Moods[0].ID, 0); err != nil {
		t.Fatal(err)
	}
	pink("after a look")
	on := true
	c.SetBlackout(&on)
	if c.State().Tools.HitLocked != "" {
		t.Fatal("blackout kept the locked color")
	}
	off := false
	c.SetBlackout(&off)
	for _, col := range HitColors {
		if err := c.SetHit(true, col, nil); err != nil {
			t.Fatal(err)
		}
		if f := c.Frames()[0]; f[16]+f[17]+f[18] == 0 && col != "white" && col != "uv" && col != "amber" {
			t.Fatalf("%s shows nothing on the wash", col)
		}
	}
	_ = c.SetHit(false, "", nil)
	if c.State().Tools.HitColor != "" {
		t.Fatal("hit still on")
	}
}
