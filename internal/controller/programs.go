package controller

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/dvnley/sonar-dmx-controller/internal/fixture"
)

// Party programs, like the built-in auto programs on Chauvet fixtures but run
// across the whole rig. Each run drives a set of color fixtures; a fixture
// belongs to at most one run. Programs move on a beat clock: either a free
// running tempo set by the speed slider, or the music beat (mic or tap).

// ProgramInfo describes a program for the UI.
type ProgramInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Programs is the catalog, in the order the UI shows it.
var Programs = []ProgramInfo{
	{"chase", "Chase"}, {"jump", "Color jump"}, {"fade", "Color fade"}, {"rainbow", "Rainbow"},
	{"wave", "Wave"}, {"pulse", "Pulse"}, {"strobe", "Strobe pop"}, {"police", "Police"},
	{"fire", "Fire"}, {"sparkle", "Sparkle"},
	{"breathe", "Breathe"}, {"heartbeat", "Heartbeat"}, {"lightning", "Lightning"},
	{"ocean", "Ocean"}, {"sunset", "Sunset"}, {"disco", "Disco"}, {"water", "Water"},
	{"waveform", "Waveform colors"},
	{"twinkle", "Twinkle"}, {"march", "Color march"}, {"fireworks", "Fireworks"},
	{"candle", "Candlelight"}, {"spooky", "Spooky"},
}

// Palettes are the program variations.
var Palettes = []struct {
	Name   string     `json:"name"`
	Colors [][3]uint8 `json:"colors"`
}{
	{"Rainbow", [][3]uint8{{255, 0, 0}, {255, 140, 0}, {255, 255, 0}, {0, 255, 0}, {0, 200, 255}, {0, 0, 255}, {160, 0, 255}}},
	{"Warm", [][3]uint8{{255, 0, 0}, {255, 60, 0}, {255, 140, 0}, {255, 200, 40}}},
	{"Cool", [][3]uint8{{0, 0, 255}, {0, 200, 255}, {120, 0, 255}, {0, 255, 120}}},
	{"Party", [][3]uint8{{255, 0, 200}, {0, 220, 255}, {255, 230, 0}, {90, 0, 255}}},
	{"Red/Blue", [][3]uint8{{255, 0, 0}, {0, 0, 255}}},
	{"Pink/Purple", [][3]uint8{{255, 40, 140}, {150, 0, 255}, {255, 0, 255}}},
	// holiday colors
	{"Christmas", [][3]uint8{{255, 0, 0}, {0, 255, 0}, {255, 170, 80}}},
	{"Candy cane", [][3]uint8{{255, 0, 0}, {255, 255, 255}}},
	{"Winter", [][3]uint8{{0, 60, 255}, {200, 220, 255}, {0, 160, 255}}},
	{"Hanukkah", [][3]uint8{{0, 40, 255}, {255, 255, 255}, {60, 150, 255}}},
	{"Gold & silver", [][3]uint8{{255, 160, 0}, {220, 225, 255}, {255, 200, 60}}},
	{"Valentine", [][3]uint8{{255, 0, 30}, {255, 40, 140}, {255, 120, 170}}},
	{"Shamrock", [][3]uint8{{0, 255, 0}, {0, 180, 40}, {255, 170, 0}}},
	{"Stars & stripes", [][3]uint8{{255, 0, 0}, {255, 255, 255}, {0, 0, 255}}},
	{"Halloween", [][3]uint8{{255, 80, 0}, {130, 0, 255}, {60, 255, 0}}},
	{"Harvest", [][3]uint8{{255, 90, 0}, {255, 160, 0}, {200, 20, 0}}},
}

// ProgramRun is one running program.
type ProgramRun struct {
	Fixtures  []int   `json:"fixtures"`
	Program   string  `json:"program"`
	Speed     float64 `json:"speed"`     // 0-100: 30-240 BPM free running, or a beat multiplier in music mode
	Size      float64 `json:"size"`      // 0-100: how far the pattern is spread across fixtures
	Variation int     `json:"variation"` // palette index
	Music     bool    `json:"music"`     // follow the music beat
	// extra color channels (amber, UV, white) kept on under the effect, on
	// lights that have them
	Amber uint8 `json:"amber,omitempty"`
	UV    uint8 `json:"uv,omitempty"`
	White uint8 `json:"white,omitempty"`
	start time.Time
	base  float64 // beats done before start, so a speed change does not jump
}

// rebase folds the beats done so far into base, before the speed changes.
func (r *ProgramRun) rebase(now time.Time) {
	r.base += now.Sub(r.start).Minutes() * r.bpm()
	r.start = now
}

// bpm is the free-running tempo for a speed setting.
func (r *ProgramRun) bpm() float64 { return 30 * math.Pow(8, clampF(r.Speed, 0, 100)/100) }

// musicRate maps the speed slider to a beat multiplier in music mode:
// 1/4, 1/2, 1, 2 or 4 steps per beat.
func (r *ProgramRun) musicRate() float64 {
	return math.Pow(2, math.Round(clampF(r.Speed, 0, 100)/25)-2)
}

// BeatClock follows the music: mic beats from the browser or taps.
type BeatClock struct {
	last   time.Time
	period time.Duration
	taps   []time.Time
	count  float64
	Source string
	// Ableton Link (Serato): the session tempo, which wins over the mic
	// and taps while it keeps coming
	linkSeen  time.Time
	linkPeers int
	// steady mic beats in a row
	micRun  int
	micLast time.Time
}

// linkLive is true while a Link session keeps announcing its tempo.
func (b *BeatClock) linkLive(now time.Time) bool {
	return !b.linkSeen.IsZero() && now.Sub(b.linkSeen) < 4*time.Second
}

// live is true while the beat clock has a beat to follow. A tapped tempo
// holds until something else sets the beat, so a DJ can tap once and leave
// it; the mic and Serato have to keep coming.
func (b *BeatClock) live(now time.Time) bool {
	if b.period <= 0 || b.last.IsZero() {
		return false
	}
	return b.Source == "tap" && len(b.taps) >= 2 || now.Sub(b.last) < 4*time.Second
}

// BeatState is the music part of GET /api/state.
type BeatState struct {
	BPM    float64 `json:"bpm"`
	Source string  `json:"source"`
	Live   bool    `json:"live"` // a beat arrived in the last few seconds
	Link   bool    `json:"link"` // following an Ableton Link session (Serato)
	Peers  int     `json:"peers,omitempty"`
}

func (b *BeatClock) beat(now time.Time, source string) {
	if source == "tap" {
		if len(b.taps) > 0 && now.Sub(b.taps[len(b.taps)-1]) > 2*time.Second {
			b.taps = nil
		}
		b.taps = append(b.taps, now)
		if len(b.taps) > 5 {
			b.taps = b.taps[len(b.taps)-5:]
		}
		if n := len(b.taps); n >= 2 {
			b.period = b.taps[n-1].Sub(b.taps[0]) / time.Duration(n-1)
		}
	} else if !b.last.IsZero() {
		gap := now.Sub(b.last)
		// fold double and half time into 70-180 BPM, then smooth
		for gap > 0 && gap < 333*time.Millisecond {
			gap *= 2
		}
		for gap > 857*time.Millisecond && gap < 3*time.Second {
			gap /= 2
		}
		if gap >= 333*time.Millisecond && gap <= 857*time.Millisecond {
			if b.period == 0 {
				b.period = gap
			} else {
				b.period = time.Duration(0.8*float64(b.period) + 0.2*float64(gap))
			}
		}
	}
	if b.period > 0 && !b.last.IsZero() && now.Sub(b.last) < 2*b.period {
		// a beat lands on the nearest whole count, so one that arrives a
		// hair late (network jitter) doesn't skip a step
		b.count = math.Max(math.Round(b.position(now)), b.count+0.5)
		b.count = math.Round(b.count)
	} else {
		b.count = math.Floor(b.position(now)) + 1
	}
	b.last = now
	b.Source = source
}

// position is the running beat count, extrapolated between beats.
func (b *BeatClock) position(now time.Time) float64 {
	if b.last.IsZero() || b.period == 0 {
		return b.count
	}
	return b.count + float64(now.Sub(b.last))/float64(b.period)
}

func (b *BeatClock) state(now time.Time) BeatState {
	s := BeatState{Source: b.Source, Live: b.live(now), Link: b.linkLive(now)}
	if s.Link {
		s.Peers = b.linkPeers
	}
	if b.period > 0 {
		s.BPM = math.Round(60/b.period.Seconds()*10) / 10
	}
	return s
}

// Beat records a beat from the mic detector or a tap.
func (c *Controller) Beat(source string) { c.BeatBPM(source, 0) }

// BeatBPM records a beat. The Mac's mic listener keeps its own steady beat
// clock and sends its tempo with each beat; that tempo is used as it is,
// because working it out again from when the messages arrive added network
// jitter and made the lights drift off the music.
func (c *Controller) BeatBPM(source string, bpm float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if source != "tap" {
		source = "mic"
	}
	now := c.now()
	if c.beats.linkLive(now) {
		return // Serato's tempo wins
	}
	b := &c.beats
	fresh := source == "tap" && (len(b.taps) == 0 || now.Sub(b.taps[len(b.taps)-1]) > 2*time.Second)
	b.beat(now, source)
	if source != "tap" {
		if bpm >= 60 && bpm <= 200 {
			b.period = time.Duration(60 / bpm * float64(time.Second))
		}
		// four steady beats from the mic: make what is playing follow them,
		// like a tap or Serato does
		if b.period > 0 && b.micRun > 0 && now.Sub(b.micLast) < 2*b.period {
			b.micRun++
		} else {
			b.micRun = 1
		}
		b.micLast = now
		if b.micRun == 4 {
			c.syncToBeat(now)
		}
		return
	}
	if fresh {
		// the first tap is the 1: it starts a bar and a phrase, so whatever
		// is playing lines up with the music from here
		b.count = math.Ceil(b.count/beatsPerPhrase) * beatsPerPhrase
		if c.club != nil {
			c.clubAdvance(now)
			c.club.origin = math.Round(c.club.pos)
		}
		return
	}
	if len(b.taps) >= 2 {
		c.syncToBeat(now)
	}
}

// syncToBeat makes whatever is playing follow the beat clock: tapping TAP
// after picking a look locks that look to the taps. Effects and movement
// switch to following the beat, a moving mood steps on the beat, and a
// still look gets a soft pulse so you can see it is in time. Called with
// mu held.
func (c *Controller) syncToBeat(now time.Time) {
	if !c.showMusic {
		speed := 50.0
		if c.showSpeedSet {
			speed = c.showSpeed
		}
		c.showSpeed, c.showMusic, c.showSpeedSet = speed, true, true
	}
	for _, r := range c.runs {
		if !r.Music {
			r.rebase(now)
			r.Music = true
		}
	}
	for _, r := range c.moves {
		r.Music = true
	}
	if c.cycle != nil {
		c.cycle.motion.Beat = true
	}
	if c.club == nil && c.cycle == nil && len(c.runs) == 0 && c.pulse == 0 {
		c.pulse = 35
	}
}

// LinkTempo takes the tempo of an Ableton Link session (Serato DJ Pro with
// Link on). The beat clock runs at that tempo, and the first time a session
// shows up the effects switch to following the beat, so they speed up and
// slow down with the DJ without anyone touching the Speed slider.
func (c *Controller) LinkTempo(bpm float64, peers int) {
	if bpm < 20 || bpm > 999 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	b := &c.beats
	if !b.linkLive(now) && !c.showMusic {
		speed := 50.0
		if c.showSpeedSet {
			speed = c.showSpeed
		}
		c.showSpeed, c.showMusic, c.showSpeedSet = speed, true, true
		for _, r := range c.runs {
			r.rebase(now)
			r.Music = true
		}
		for _, r := range c.moves {
			r.Music = true
		}
	}
	// fold DJ tempos like 70 or 175 into the range the lights like
	for bpm < 70 {
		bpm *= 2
	}
	for bpm > 180 {
		bpm /= 2
	}
	b.count = b.position(now)
	b.period = time.Duration(60 / bpm * float64(time.Second))
	b.last, b.linkSeen, b.linkPeers, b.Source = now, now, peers, "link"
}

// StartProgram runs a program on the given color fixtures (nil = all),
// taking them out of any other run. Re-sending the same program keeps its
// phase, so dragging the speed slider does not restart it.
func (c *Controller) StartProgram(targets []int, run ProgramRun) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !validProgram(run.Program) {
		return fmt.Errorf("unknown program %q", run.Program)
	}
	idx, err := c.indexes(targets)
	if err != nil {
		return err
	}
	var fx []int
	for _, i := range c.unlockedOnly(idx) {
		if c.cfg.Fixtures[i].HasColor() {
			fx = append(fx, i)
		}
	}
	if len(fx) == 0 {
		if len(c.unlockedOnly(idx)) < len(idx) {
			return errors.New("those lights are locked: unlock them to give them an effect")
		}
		return errors.New("no color fixtures in that selection")
	}
	sort.Ints(fx)
	run.Fixtures = fx
	run.Variation = clamp(run.Variation, 0, len(Palettes)-1)
	run.start = c.now()
	for _, r := range c.runs {
		if r.Program == run.Program && sameInts(r.Fixtures, fx) {
			r.rebase(run.start)
			run.base = r.base
			if run.Amber == 0 && run.UV == 0 && run.White == 0 {
				// a speed or color change keeps the extra channels
				run.Amber, run.UV, run.White = r.Amber, r.UV, r.White
			}
		}
	}
	c.removeFromRuns(fx)
	c.rainbowSec = 0
	c.stopMotion()
	c.runs = append(c.runs, &run)
	return nil
}

// StopProgram stops programs on the given fixtures (nil = all).
func (c *Controller) StopProgram(targets []int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if targets == nil {
		c.runs = nil
		return nil
	}
	idx, err := c.indexes(targets)
	if err != nil {
		return err
	}
	c.removeFromRuns(idx)
	return nil
}

// removeFromRuns must be called with mu held.
func (c *Controller) removeFromRuns(idx []int) {
	drop := map[int]bool{}
	for _, i := range idx {
		drop[i] = true
	}
	var keep []*ProgramRun
	for _, r := range c.runs {
		var fx []int
		for _, i := range r.Fixtures {
			if !drop[i] {
				fx = append(fx, i)
			}
		}
		if len(fx) > 0 {
			r.Fixtures = fx
			keep = append(keep, r)
		}
	}
	c.runs = keep
}

// applyPrograms overwrites the colors of fixtures that are in a run.
// Called with mu held, on a copy of the patch.
func (c *Controller) applyPrograms(fixtures []fixture.Fixture, now time.Time) {
	for _, r := range c.runs {
		var pos float64
		if r.Music && c.beats.period > 0 {
			pos = c.beats.position(now) * r.musicRate()
		} else {
			pos = r.base + now.Sub(r.start).Minutes()*r.bpm()
		}
		n := len(r.Fixtures)
		for k, i := range r.Fixtures {
			if i >= len(fixtures) || !fixtures[i].Enabled {
				continue
			}
			rgb, level := programColor(r, pos, k, n)
			if r.Program == "waveform" {
				rgb, level = c.waveformColor(r, now, k, n)
			}
			f := fixtures[i]
			f.Values = append(fixture.Values(nil), f.Values...)
			setRGB(&f, scale8(rgb[0], level), scale8(rgb[1], level), scale8(rgb[2], level))
			if r.Amber > 0 || r.UV > 0 || r.White > 0 {
				setExtras(&f, r.Amber, r.UV, r.White, level)
			}
			if r.Program == "candle" {
				// candles glow on the amber channel where there is one
				if a := f.Find(fixture.Amber); a >= 0 {
					f.Values[a] = max(f.Values[a], scale8(200, level))
				}
			}
			if r.Program == "water" {
				whiteFromRGB(&f) // the crests use a real white channel when there is one
			}
			fixtures[i] = f
		}
	}
}

// programColor is the heart of the programs: the color and level (0-1) of
// fixture k of n at beat position pos.
func programColor(r *ProgramRun, pos float64, k, n int) ([3]uint8, float64) {
	pal := Palettes[clamp(r.Variation, 0, len(Palettes)-1)].Colors
	spread := clampF(r.Size, 0, 100) / 100 // 0 = all fixtures together, 1 = spread across the rig
	off := float64(k) / float64(max(n, 1)) * spread
	at := func(x float64) [3]uint8 {
		m := float64(len(pal))
		x = math.Mod(math.Mod(x, m)+m, m)
		return pal[int(x)]
	}
	beat := math.Floor(pos)
	frac := pos - beat
	switch r.Program {
	case "chase":
		width := 1 + int(spread*float64(n-1)/2)
		step := int(beat) % max(n, 1)
		on := false
		for w := 0; w < width; w++ {
			if (step+w)%n == k {
				on = true
			}
		}
		if !on {
			return [3]uint8{}, 0
		}
		return at(beat / float64(max(n, 1))), 1
	case "jump":
		return at(beat + math.Round(off*float64(n))), 1
	case "fade":
		x := pos/4 + off*float64(len(pal))
		a, b := at(math.Floor(x)), at(math.Floor(x)+1)
		return mixRGB(a, b, x-math.Floor(x)), 1
	case "rainbow":
		h := math.Mod(pos/16+off, 1)
		r8, g8, b8 := hsv(h, 1, 1)
		return [3]uint8{r8, g8, b8}, 1
	case "wave":
		level := 0.5 + 0.5*math.Sin(2*math.Pi*(pos/4-off))
		return at(pos / 8), level
	case "pulse":
		return at(beat), math.Exp(-frac * 4)
	case "strobe":
		if frac < 0.12 {
			return [3]uint8{255, 255, 255}, 1
		}
		return at(beat), 0.15
	case "police":
		half := int(math.Floor(pos * 2))
		side := k < (n+1)/2
		if (half%2 == 0) == side {
			if half%2 == 0 {
				return [3]uint8{255, 0, 0}, 1
			}
			return [3]uint8{0, 0, 255}, 1
		}
		return [3]uint8{}, 0
	case "fire":
		t := math.Floor(pos * 6)
		flick := 0.55 + 0.45*noise(t, k)
		return mixRGB([3]uint8{255, 30, 0}, [3]uint8{255, 140, 0}, noise(t+7, k)), flick
	case "breathe":
		// slow swell up and down through the palette, never fully dark
		level := 0.12 + 0.88*(0.5-0.5*math.Cos(2*math.Pi*(pos/8-off)))
		return at(math.Floor(pos/8 - off)), level
	case "heartbeat":
		// two quick thumps per beat pair, then rest
		t := math.Mod(pos-off*2, 2)
		level := 0.08 + math.Exp(-t*9) + 0.7*math.Exp(-math.Max(0, t-0.35)*9)*b2f(t > 0.35)
		return at(math.Floor((pos - off*2) / 2)), clampF(level, 0, 1)
	case "lightning":
		// deep blue sky with sudden white flickers
		t := math.Floor(pos * 8)
		if noise(math.Floor(pos/2), k) > 0.55 && math.Mod(pos, 2) < 0.4 && noise(t, k) > 0.35 {
			return [3]uint8{255, 255, 255}, 1
		}
		return [3]uint8{10, 0, 90}, 0.6
	case "ocean":
		// rolling blues and teals
		x := 0.5 + 0.5*math.Sin(2*math.Pi*(pos/10-off)) // color
		y := 0.55 + 0.45*math.Sin(2*math.Pi*(pos/6-off*0.7)+1)
		return mixRGB([3]uint8{0, 30, 255}, [3]uint8{0, 220, 180}, x), y
	case "water":
		// rippling water: three waves at odd speeds cross the rig in
		// different directions, so blue rolls between the lights and white
		// flickers where the crests meet, like light through a pool
		w := math.Max(spread, 0.6)
		o := float64(k) / float64(max(n, 1)) * w
		s := math.Sin(2*math.Pi*(pos/3-o*1.3)) + math.Sin(2*math.Pi*(pos/4.7+o*0.8)+1.7) +
			0.6*math.Sin(2*math.Pi*(pos*0.9-o*2.1)+float64(k))
		c := clampF((s+2.6)/5.2, 0, 1)
		col := mixRGB([3]uint8{0, 25, 255}, [3]uint8{0, 150, 255}, c)
		crest := math.Pow(c, 4)
		col = mixRGB(col, [3]uint8{235, 245, 255}, crest*1.4)
		return col, 0.4 + 0.6*c
	case "sunset":
		// a long slow drift through warm colors
		sun := [][3]uint8{{255, 140, 0}, {255, 50, 0}, {255, 0, 60}, {170, 0, 200}, {255, 50, 0}}
		x := math.Mod(pos/16+off, float64(len(sun)))
		i := int(x)
		return mixRGB(sun[i], sun[(i+1)%len(sun)], x-float64(i)), 1
	case "disco":
		// a new random bright color every half beat
		t := math.Floor(pos*2) + float64(k)*3
		h := noise(t, k)
		r8, g8, b8 := hsv(h, 1, 1)
		return [3]uint8{r8, g8, b8}, 1
	case "twinkle":
		// like a string of fairy lights: each light holds a color and
		// gently twinkles, with the odd bright white glint
		c0 := at(math.Floor(pos/8) + math.Round(off*float64(n)))
		t := pos * 1.5
		i0 := math.Floor(t)
		u := t - i0
		u = u * u * (3 - 2*u)
		level := 0.3 + 0.7*(noise(i0, k)*(1-u)+noise(i0+1, k)*u)
		g := math.Floor(pos * 3)
		if noise(g+500, k) > 0.88 {
			glint := 1 - (pos*3 - g)
			return mixRGB(c0, [3]uint8{255, 255, 255}, glint*0.8), 1
		}
		return c0, level
	case "march":
		// the colors step along one by one, each change a quick soft fade
		x := pos - off*float64(len(pal))
		i := math.Floor(x)
		t := clampF((x-i-0.75)/0.25, 0, 1)
		return mixRGB(at(i), at(i+1), t), 1
	case "fireworks":
		// bursts of color that flash white, fade and crackle, then dark
		x := pos/2 + noise(3, k)*spread
		b := math.Floor(x)
		t := (x - b) * 2 // beats since the burst
		col := at(math.Floor(noise(b, k) * float64(len(pal))))
		if t < 0.08 {
			return [3]uint8{255, 255, 255}, 1
		}
		level := math.Exp(-(t - 0.08) * 1.8)
		if t > 0.5 && noise(math.Floor(pos*16), k) < 0.45 {
			level *= 0.25 // crackle
		}
		return col, level
	case "candle":
		// a soft, warm, never-still flicker
		t := pos * 3
		i0 := math.Floor(t)
		u := t - i0
		w := noise(i0, k)*(1-u) + noise(i0+1, k)*u
		level := 0.65 + 0.35*w
		if noise(math.Floor(pos*12), k) > 0.93 {
			level *= 0.7 // a quick gutter
		}
		return mixRGB([3]uint8{255, 90, 0}, [3]uint8{255, 150, 30}, w), level
	case "spooky":
		// slow drift through the colors, with a dying-bulb flicker now
		// and then
		x := pos/6 + off*float64(len(pal))
		col := mixRGB(at(math.Floor(x)), at(math.Floor(x)+1), x-math.Floor(x))
		level := 0.55 + 0.45*math.Sin(2*math.Pi*pos/8)
		if noise(math.Floor(pos/3), k) > 0.6 && math.Mod(pos, 3) < 0.6 && noise(math.Floor(pos*14), k) > 0.4 {
			level = 0.03
		}
		return col, level
	case "sparkle":
		t := math.Floor(pos * 4)
		if noise(t, k) > 0.8 {
			return [3]uint8{255, 255, 255}, 1
		}
		return at(pos/8 + off*float64(len(pal))), 0.6
	}
	return [3]uint8{}, 0
}

// whiteFromRGB moves the white part of a color onto the white channel.
func whiteFromRGB(f *fixture.Fixture) {
	w, r, g, b := f.Find(fixture.White), f.Find(fixture.Red), f.Find(fixture.Green), f.Find(fixture.Blue)
	if w < 0 || r < 0 || g < 0 || b < 0 {
		return
	}
	m := min(f.Values[r], f.Values[g], f.Values[b])
	f.Values[w] = m
	f.Values[r] -= m
	f.Values[g] -= m
	f.Values[b] -= m
}

// noise is a cheap deterministic 0-1 hash for flicker effects.
func noise(t float64, k int) float64 {
	x := math.Sin(t*12.9898+float64(k)*78.233) * 43758.5453
	return x - math.Floor(x)
}

func mixRGB(a, b [3]uint8, t float64) [3]uint8 {
	var out [3]uint8
	for i := range out {
		out[i] = uint8(math.Round(float64(a[i]) + (float64(b[i])-float64(a[i]))*t))
	}
	return out
}

func scale8(v uint8, level float64) uint8 { return uint8(math.Round(float64(v) * clampF(level, 0, 1))) }

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func validProgram(id string) bool {
	for _, p := range Programs {
		if p.ID == id {
			return true
		}
	}
	return false
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SetGroup changes brightness or on/off for several fixtures at once.
func (c *Controller) SetGroup(targets []int, brightness *int, enabled *bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	idx, err := c.indexes(targets)
	if err != nil {
		return err
	}
	for _, i := range idx {
		f := &c.cfg.Fixtures[i]
		if brightness != nil {
			f.Brightness = clamp(*brightness, 0, 100)
		}
		if enabled != nil {
			f.Enabled = *enabled
		}
	}
	c.changed()
	return nil
}

// SetPosition places a fixture on the stage map (0-1 across and down).
func (c *Controller) SetPosition(index int, x, y float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index < 0 || index >= len(c.cfg.Fixtures) {
		return fmt.Errorf("no fixture %d", index)
	}
	c.cfg.Fixtures[index].Pos = &fixture.Point{X: clampF(x, 0, 1), Y: clampF(y, 0, 1)}
	c.changed()
	return nil
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
