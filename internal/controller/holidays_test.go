package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHolidayLooksAreWellFormed(t *testing.T) {
	for _, sl := range holidayLooks {
		if sl.holiday == "" {
			t.Errorf("%s has no holiday", sl.name)
		}
		for _, p := range []lookPart{sl.wash, sl.spider} {
			if p.program != "" && !validProgram(p.program) {
				t.Errorf("%s: unknown program %q", sl.name, p.program)
			}
		}
	}
	for _, name := range []string{"Christmas", "Candy cane", "Winter", "Hanukkah", "Gold & silver", "Valentine", "Shamrock", "Stars & stripes", "Halloween", "Harvest"} {
		if palette(name) == 0 {
			t.Errorf("no palette %q", name)
		}
	}
}

// Every new effect lights something over a few beats, and stays in range.
func TestHolidayEffectsLight(t *testing.T) {
	for _, prog := range []string{"twinkle", "march", "fireworks", "candle", "spooky"} {
		r := &ProgramRun{Program: prog, Variation: palette("Christmas"), Size: 100}
		lit := false
		for pos := 0.0; pos < 16; pos += 0.05 {
			for k := 0; k < 3; k++ {
				rgb, level := programColor(r, pos, k, 3)
				if level < 0 || level > 1 {
					t.Fatalf("%s level %v", prog, level)
				}
				if level > 0.2 && rgb != [3]uint8{} {
					lit = true
				}
			}
		}
		if !lit {
			t.Errorf("%s never lit", prog)
		}
	}
}

// A saved config with its own looks gets the holiday looks once, after the
// update, without losing anything; a holiday look deleted later stays gone.
func TestHolidayLooksAddedToOldConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c, err := New(path, &fakeNet{})
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.cfg.Moods = []Mood{{ID: "mine", Name: "My look", Master: 42}}
	c.cfg.HolidayLooks = false // as saved by the older app
	c.mu.Unlock()
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	c2, err := New(path, &fakeNet{})
	if err != nil {
		t.Fatal(err)
	}
	moods := c2.cfg.Moods
	if len(moods) != 1+len(holidayLooks) || moods[0].Name != "My look" || moods[0].Master != 42 {
		t.Fatalf("moods after update: %d, first %+v", len(moods), moods[0])
	}
	if moods[1].Holiday != "christmas" {
		t.Fatalf("holiday tag: %+v", moods[1].Holiday)
	}
	// delete one, save, reload: it is not added again
	c2.mu.Lock()
	c2.cfg.Moods = c2.cfg.Moods[:len(c2.cfg.Moods)-1]
	c2.mu.Unlock()
	if err := c2.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var saved Config
	_ = json.Unmarshal(data, &saved)
	if !saved.HolidayLooks {
		t.Fatal("flag not saved")
	}
	c3, _ := New(path, &fakeNet{})
	if len(c3.cfg.Moods) != len(holidayLooks) {
		t.Fatalf("deleted look came back: %d", len(c3.cfg.Moods))
	}
}

// The Halloween look puts the spider's UV on under the effect, and a speed
// change keeps it on.
func TestHalloweenSpiderUV(t *testing.T) {
	c, err := New("", &fakeNet{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	c.AddStarterMoods()
	id := ""
	for _, m := range c.cfg.Moods {
		if m.Name == "Halloween" {
			id = m.ID
		}
	}
	if err := c.PlayMood(id, 0); err != nil {
		t.Fatal(err)
	}
	uvOn := func() bool {
		for i := 0; i < 40; i++ {
			now = now.Add(100 * time.Millisecond)
			if c.Frames()[0][39] > 0 { // spider at 34, UV on its ch 7
				return true
			}
		}
		return false
	}
	if !uvOn() {
		t.Fatal("spider UV off in Halloween")
	}
	var spider []int
	for _, r := range c.State().Perform.Runs {
		if r.UV > 0 {
			spider = r.Fixtures
		}
	}
	if err := c.StartProgram(spider, ProgramRun{Program: "spooky", Speed: 80, Variation: palette("Halloween")}); err != nil {
		t.Fatal(err)
	}
	if !uvOn() {
		t.Fatal("UV lost after a speed change")
	}
}
