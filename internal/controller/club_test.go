package controller

import (
	"testing"
	"time"
)

func washSum(f []byte) int { return int(f[16]) + int(f[17]) + int(f[18]) }

func on(b bool) *bool { return &b }

func TestClubPumpsOnTheBeat(t *testing.T) {
	c, now := rigTest(t)
	if err := c.SetClub(ClubSettings{Mode: "pump"}); err != nil {
		t.Fatal(err)
	}
	s := c.State().Club
	if !s.On || s.Mode != "pump" || s.BPM != 120 || s.Section != secGroove {
		t.Fatalf("state %+v", s)
	}
	// 120 BPM: a beat every 500 ms. Bright on the kick, dipped mid-beat.
	*now = now.Add(500 * time.Millisecond)
	kickF := c.Frames()[0]
	*now = now.Add(150 * time.Millisecond)
	midF := c.Frames()[0]
	if washSum(kickF) <= washSum(midF)*2 {
		t.Fatalf("no pump: kick %v mid %v", kickF[16:19], midF[16:19])
	}
	if kickF[5] <= midF[5] { // spots brightness on ch 6
		t.Fatalf("spots should pump too: %d vs %d", kickF[5], midF[5])
	}
}

func TestClubBuildEndsInADrop(t *testing.T) {
	c, now := rigTest(t)
	_ = c.SetClub(ClubSettings{Mode: "four"})
	bars := 2
	if err := c.SetClub(ClubSettings{BuildBars: &bars, Action: "build"}); err != nil {
		t.Fatal(err)
	}
	if s := c.State().Club; s.Section != secBuild {
		t.Fatalf("section %q", s.Section)
	}
	// 8 beats of build at 120 BPM, then the drop's white hit
	for i := 0; i < 35; i++ {
		*now = now.Add(100 * time.Millisecond)
		c.Frames()
	}
	if s := c.State().Club; s.Section != secBuild || s.Progress < 0.8 {
		t.Fatalf("still building: %+v", s)
	}
	*now = now.Add(600 * time.Millisecond)
	f := c.Frames()[0]
	if s := c.State().Club; s.Section != secDrop || s.Bar != 0 {
		t.Fatalf("drop: %+v", s)
	}
	if f[16] != 255 || f[17] != 255 || f[18] != 255 || f[37] != 255 {
		t.Fatalf("the drop starts white: wash %v spider %v", f[16:19], f[33:43])
	}
}

func TestClubLocksToTaps(t *testing.T) {
	c, now := rigTest(t)
	_ = c.SetClub(ClubSettings{Mode: "rave"})
	for i := 0; i < 5; i++ {
		c.Beat("tap")
		*now = now.Add(400 * time.Millisecond) // 150 BPM
	}
	c.Frames()
	s := c.State().Club
	if !s.Locked || s.BPM != 150 {
		t.Fatalf("should follow the taps: %+v", s)
	}
	// tap on the 1 makes this beat the start of a phrase
	_ = c.SetClub(ClubSettings{Action: "one"})
	if s := c.State().Club; s.Bar != 0 || s.Beat != 0 {
		t.Fatalf("on the 1: %+v", s)
	}
}

func TestClubAutoBuildsEveryOtherPhrase(t *testing.T) {
	c, now := rigTest(t)
	_ = c.SetClub(ClubSettings{Mode: "groove"})
	seen := map[string]bool{}
	for i := 0; i < 700; i++ { // 70 s = 140 beats at 120 BPM
		*now = now.Add(100 * time.Millisecond)
		c.Frames()
		seen[c.State().Club.Section] = true
	}
	if !seen[secBuild] || !seen[secDrop] {
		t.Fatalf("sections seen %v", seen)
	}
}

func TestClubStopsWhenSomethingElsePlays(t *testing.T) {
	c, _ := rigTest(t)
	_ = c.SetClub(ClubSettings{Mode: "pingpong"})
	if err := c.StartProgram(nil, ProgramRun{Program: "rainbow"}); err != nil {
		t.Fatal(err)
	}
	if c.State().Club.On {
		t.Fatal("a program should stop the beat show")
	}
	_ = c.SetClub(ClubSettings{On: on(true)})
	if !c.State().Club.On {
		t.Fatal("on")
	}
	if len(c.State().Perform.Runs) != 0 {
		t.Fatal("the beat show takes over from programs")
	}
	_ = c.SetClub(ClubSettings{On: on(false)})
	if c.State().Club.On {
		t.Fatal("off")
	}
	if c.SetClub(ClubSettings{Mode: "nope"}) == nil {
		t.Fatal("bad mode")
	}
}

func TestClubBreakOnTheMic(t *testing.T) {
	c, now := rigTest(t)
	_ = c.SetClub(ClubSettings{Mode: "pump"})
	step := func(level float64, n int) {
		for i := 0; i < n; i++ {
			*now = now.Add(100 * time.Millisecond)
			c.AutoLevel(level)
			c.Frames()
		}
	}
	step(0.2, 100) // loud for 10 s
	step(0.01, 20) // goes quiet
	if s := c.State().Club.Section; s != secBreak {
		t.Fatalf("quiet part should be a break, got %q", s)
	}
	step(0.25, 30) // the music comes back
	if s := c.State().Club.Section; s != secDrop {
		t.Fatalf("loud again should drop, got %q", s)
	}
}

func TestTapSyncsTheLook(t *testing.T) {
	c, now := rigTest(t)
	// a look with effects, then TAP: the effects follow the taps
	if err := c.StartProgram(nil, ProgramRun{Program: "chase", Speed: 50}); err != nil {
		t.Fatal(err)
	}
	if c.State().Show.Music {
		t.Fatal("not following yet")
	}
	for i := 0; i < 4; i++ {
		c.Beat("tap")
		*now = now.Add(476 * time.Millisecond) // 126 BPM
	}
	st := c.State()
	if !st.Show.Music || !st.Perform.Runs[0].Music || !st.Perform.Beat.Live {
		t.Fatalf("tap should sync the look: %+v %+v", st.Show, st.Perform.Beat)
	}
	// the first tap of a new run of taps is the 1 of a phrase
	*now = now.Add(5 * time.Second)
	c.Beat("tap")
	if p := c.beats.position(*now); int(p)%beatsPerPhrase != 0 {
		t.Fatalf("first tap should start a phrase, at %v", p)
	}
	// in the beat show it lines the bars up too
	_ = c.SetClub(ClubSettings{Mode: "four"})
	*now = now.Add(5 * time.Second)
	c.Frames()
	c.Beat("tap")
	if s := c.State().Club; s.Bar != 0 || s.Beat != 0 {
		t.Fatalf("first tap is the 1: %+v", s)
	}
}

func TestTapPulsesAStillLook(t *testing.T) {
	c, now := rigTest(t)
	for i := 0; i < 3; i++ {
		c.Beat("tap")
		*now = now.Add(500 * time.Millisecond)
	}
	if c.pulse == 0 {
		t.Fatal("a still look should pulse with the taps")
	}
}

func TestOneColorRoutinesNeverFlash(t *testing.T) {
	for _, mode := range []string{"hits", "colorpump", "swell", "snap"} {
		c, now := rigTest(t)
		_ = c.SetClub(ClubSettings{Mode: mode})
		if !c.State().Club.NoFlash {
			t.Fatalf("%s should report no flashing", mode)
		}
		levels := map[int]bool{}
		for i := 0; i < 1500; i++ { // 75 s at 120 BPM: groove, a build and a drop
			*now = now.Add(50 * time.Millisecond)
			f := c.Frames()[0]
			wash, spider := f[16:19], f[34:37]
			if f[37] != 0 || f[38] != 0 || f[39] != 0 || f[40] != 0 { // spider white, amber, UV, strobe
				t.Fatalf("%s: spider extras on %v", mode, f[33:43])
			}
			if wash[0] > 200 && wash[1] > 200 && wash[2] > 200 {
				t.Fatalf("%s: white on the wash %v", mode, wash)
			}
			// one color: the wash and spider show the same thing
			for j := 0; j < 3; j++ {
				if d := int(wash[j]) - int(spider[j]); d > 2 || d < -2 {
					t.Fatalf("%s: wash %v spider %v", mode, wash, spider)
				}
			}
			levels[washSum(f)/40] = true
		}
		if len(levels) < 4 {
			t.Fatalf("%s should move a lot, levels seen %v", mode, levels)
		}
	}
}

func TestNoFlashSwitch(t *testing.T) {
	c, now := rigTest(t)
	nf := true
	_ = c.SetClub(ClubSettings{Mode: "rave", NoFlash: &nf})
	_ = c.SetClub(ClubSettings{Action: "drop"})
	for i := 0; i < 400; i++ {
		*now = now.Add(50 * time.Millisecond)
		if f := c.Frames()[0]; f[37] != 0 {
			t.Fatalf("white flash on the spider with no flashing on, frame %d", i)
		}
	}
}

func TestColorPumpButtonStaysSteady(t *testing.T) {
	c, now := rigTest(t)
	off := false
	_ = c.SetClub(ClubSettings{Mode: "colorpump", NoFlash: on(true), AutoBuild: &off})
	colors := map[[3]byte]bool{}
	for i := 0; i < 1600; i++ { // 80 s
		*now = now.Add(50 * time.Millisecond)
		if i%10 == 0 {
			c.AutoLevel(0.2 + 0.18*float64(i%40/20)) // the mic swinging loud and quiet
		}
		f := c.Frames()[0]
		if s := c.State().Club.Section; s != secGroove {
			t.Fatalf("color pump should not build, drop or break by itself: %q at %d", s, i)
		}
		if i%10 == 0 { // on every beat at 120 BPM
			colors[[3]byte{f[16], f[17], f[18]}] = true
		}
	}
	if len(colors) < 3 {
		t.Fatalf("a new color every beat, saw %d", len(colors))
	}
}
