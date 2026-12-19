package controller

import (
	"fmt"
	"math"
	"time"

	"github.com/dvnley/sonar-dmx-controller/internal/fixture"
)

// Beat show: club-style routines that run the whole rig on the beat. The
// spots, the wash and the spider each get their own part, the music is
// counted in bars (4 beats) and phrases (8 bars), and the show builds up and
// drops like a DJ set: the last bars before a new phrase get faster and
// brighter, a split second of dark, then a white hit and the busiest version
// of the routine. Build, Drop and Break buttons do the same by hand.
//
// The beat comes from Serato (Ableton Link), the Mac's mic or TAP; with
// none, the show keeps its own tempo from the Speed slider.

// ClubModeInfo describes a beat show routine for the UI.
type ClubModeInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Desc string `json:"desc"`
}

// ClubModes is the catalog, in the order the UI shows it.
var ClubModes = []ClubModeInfo{
	{"pump", "Pump", "Everything pumps with the kick drum, like the master going up and down on the beat"},
	{"hits", "Color hits", "The whole rig in one color, a new color on every beat, hitting hard and dying away"},
	{"colorpump", "Color pump", "Like the build-up, held steady: a new color slams in on every beat and dies away"},
	{"swell", "Color swell", "One color swells up through the bar and cuts to the next color on the 1"},
	{"snap", "Color snap", "Solid color at full, snapping to a new one on every beat"},
	{"four", "Four on the floor", "A hit on every beat: wash on 1 and 3, spider on 2 and 4, spots jump to a new spot"},
	{"pingpong", "Ping pong", "The color bounces between wash and spider, the spots swing side to side with it"},
	{"rave", "Rave", "Fast color jumps, spider strobes on the off-beat, spots spin a circle every bar"},
	{"callanswer", "Call & answer", "Wash plays a bar, spider answers, spots get a bar, then everyone together"},
	{"groove", "Slow groove", "Smooth color fades over each bar with a soft bump, for hip hop and R&B"},
}

// Club sections.
const (
	secGroove = "groove"
	secBuild  = "build"
	secDrop   = "drop"
	secBreak  = "break"
)

const beatsPerBar, barsPerPhrase = 4, 8
const beatsPerPhrase = beatsPerBar * barsPerPhrase

// clubPalettes are the color sets "Mix" goes through, one per phrase.
var clubPalettes = []int{3, 0, 5, 2, 1, 4}

type club struct {
	mode      string
	colors    int  // palette index, -1 = a new one every phrase
	autoBuild bool // build up and drop every other phrase by itself
	buildBars int  // 2, 4 or 8
	feel      float64
	pump      float64 // 0-100 extra pump on top of the routine
	noFlash   bool    // no white flashes or strobing anywhere

	pos    float64 // beats since the start, fractional
	last   time.Time
	locked bool    // following a live beat
	offset float64 // beat clock position minus pos while locked
	origin float64 // pos of the first beat of a phrase

	section   string
	secStart  float64 // pos the section started
	secLen    float64 // beats (builds)
	builtFor  int     // the phrase whose auto build has been done
	dropAt    time.Time
	micBreak  bool      // the break came from the mic going quiet
	loudSince time.Time // mic: when the music got loud again
}

// ClubState is the beat show part of GET /api/state.
type ClubState struct {
	On        bool           `json:"on"`
	Mode      string         `json:"mode"`
	Colors    int            `json:"colors"`
	AutoBuild bool           `json:"auto_build"`
	BuildBars int            `json:"build_bars"`
	Feel      float64        `json:"feel"`
	Pump      float64        `json:"pump"`
	NoFlash   bool           `json:"no_flash"`
	Section   string         `json:"section"`
	Progress  float64        `json:"progress"`             // 0-1 through a build
	Beat      int            `json:"beat"`                 // 0-3 in the bar
	Bar       int            `json:"bar"`                  // 0-7 in the phrase
	Phase     float64        `json:"phase"`                // 0-32 beats into the phrase
	BuildFrom float64        `json:"build_from,omitempty"` // phase where a build started
	BPM       float64        `json:"bpm"`
	Locked    bool           `json:"locked"` // on a live beat (Serato, mic or tap)
	Modes     []ClubModeInfo `json:"modes"`
}

// ClubSettings is what POST /api/club changes; nil fields stay as they are.
type ClubSettings struct {
	On        *bool    `json:"on"`
	Mode      string   `json:"mode"`
	Colors    *int     `json:"colors"`
	AutoBuild *bool    `json:"auto_build"`
	BuildBars *int     `json:"build_bars"`
	Feel      *float64 `json:"feel"`
	Pump      *float64 `json:"pump"`
	NoFlash   *bool    `json:"no_flash"`
	Action    string   `json:"action"` // build, drop, break, one (tap on the 1)
}

func validClubMode(id string) bool {
	for _, m := range ClubModes {
		if m.ID == id {
			return true
		}
	}
	return false
}

// SetClub starts, changes or stops the beat show.
func (c *Controller) SetClub(s ClubSettings) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.Mode != "" && !validClubMode(s.Mode) {
		return fmt.Errorf("unknown beat show %q", s.Mode)
	}
	now := c.now()
	if s.On != nil && !*s.On {
		c.club = nil
		return nil
	}
	if c.club == nil {
		if s.Mode == "" && (s.On == nil || !*s.On) {
			return fmt.Errorf("the beat show is not running")
		}
		c.startClub(now)
	}
	k := c.club
	if s.Mode != "" {
		k.mode = s.Mode
	}
	if s.Colors != nil {
		k.colors = clamp(*s.Colors, -1, len(Palettes)-1)
	}
	if s.AutoBuild != nil {
		k.autoBuild = *s.AutoBuild
	}
	if s.BuildBars != nil {
		k.buildBars = clamp(*s.BuildBars, 1, 16)
	}
	if s.Feel != nil {
		f := *s.Feel
		if f != 0.5 && f != 2 {
			f = 1
		}
		k.feel = f
	}
	if s.Pump != nil {
		k.pump = clampF(*s.Pump, 0, 100)
	}
	if s.NoFlash != nil {
		k.noFlash = *s.NoFlash
	}
	c.clubAdvance(now)
	switch s.Action {
	case "build":
		start := math.Ceil(k.pos)
		k.section, k.secStart, k.secLen = secBuild, start, float64(k.buildBars*beatsPerBar)
		k.origin = start + k.secLen // the drop starts a new phrase
	case "drop":
		c.clubDrop(k.pos, now)
	case "break":
		k.micBreak = false
		if k.section == secBreak {
			k.section, k.secStart = secGroove, k.pos
		} else {
			k.section, k.secStart = secBreak, k.pos
		}
	case "one":
		k.origin = math.Round(k.pos)
	}
	return nil
}

// startClub must be called with mu held. It takes the rig over: whatever
// else was running stops, and Auto turns off.
func (c *Controller) startClub(now time.Time) {
	c.stopMotion()
	c.runs, c.moves, c.rainbowSec = nil, nil, 0
	c.fades = map[int]*fade{}
	c.blackout = false
	if c.auto.on {
		c.auto.on, c.cfg.AutoOn = false, false
	}
	c.club = &club{mode: "pump", colors: -1, autoBuild: true, buildBars: 4, feel: 1,
		last: now, section: secGroove, builtFor: -1}
	// every light joins in, at full brightness if it was off
	for i := range c.cfg.Fixtures {
		f := &c.cfg.Fixtures[i]
		if clubRole(*f) == "" || c.isLocked(i) {
			continue
		}
		f.Enabled = true
		if f.Brightness == 0 {
			f.Brightness = 100
		}
	}
	c.playing = "Beat show"
	c.changed()
}

// clubBPM is the tempo the show runs at, before the feel.
func (c *Controller) clubBPM(now time.Time) float64 {
	if c.beatLive(now) {
		return 60 / c.beats.period.Seconds()
	}
	speed := 50.0
	if c.showSpeedSet {
		speed = c.showSpeed
	}
	return 60 + 1.2*speed // 60-180 BPM, 120 in the middle
}

// clubAdvance moves the show's beat count on to now. While a live beat is
// coming in it is locked to the beat clock; without one it keeps counting
// at the last tempo, so losing the mic for a moment does not stop the show.
// Called with mu held.
func (c *Controller) clubAdvance(now time.Time) {
	k := c.club
	dt := now.Sub(k.last).Seconds()
	k.last = now
	if dt < 0 || dt > 1 {
		dt = 0
	}
	if c.beatLive(now) && k.feel == 1 {
		bp := c.beats.position(now)
		if !k.locked {
			// snap onto the beat without jumping more than half a beat
			k.offset = math.Round(bp - k.pos)
			k.locked = true
		}
		if p := bp - k.offset; p >= k.pos-0.5 {
			k.pos = p
		}
		return
	}
	k.locked = false
	k.pos += dt * c.clubBPM(now) / 60 * k.feel
}

// clubDrop starts the drop at pos. Called with mu held.
func (c *Controller) clubDrop(pos float64, now time.Time) {
	k := c.club
	k.section, k.secStart, k.secLen = secDrop, pos, beatsPerPhrase
	k.origin = math.Round(pos)
	k.dropAt = now
}

// clubTick runs the show's structure: builds that end in drops, the end of
// a drop, and drops and breaks heard on the mic. The output loop calls it
// before each frame. Called with mu held.
func (c *Controller) clubTick(now time.Time) {
	k := c.club
	c.clubAdvance(now)
	rel := k.pos - k.origin
	phrase := int(math.Floor(rel / beatsPerPhrase))
	inPhrase := rel - float64(phrase)*beatsPerPhrase
	switch k.section {
	case secBuild:
		if k.pos >= k.secStart+k.secLen {
			c.clubDrop(k.secStart+k.secLen, now)
		}
	case secDrop:
		if k.pos >= k.secStart+k.secLen {
			k.section, k.secStart = secGroove, k.pos
			k.builtFor = phrase // the next build waits a phrase
		}
	case secGroove:
		bl := float64(k.buildBars * beatsPerBar)
		if bl > beatsPerPhrase {
			bl = beatsPerPhrase
		}
		if k.autoBuild && phrase%2 == 1 && phrase != k.builtFor && inPhrase >= beatsPerPhrase-bl {
			k.builtFor = phrase
			start := k.origin + float64(phrase+1)*beatsPerPhrase - bl
			k.section, k.secStart, k.secLen = secBuild, start, bl
		}
	}

	// the mic: a sudden jump in loudness is a drop, a loud part going
	// quiet is a break (and the music coming back drops again)
	if !k.autoBuild || !c.autoListening(now) {
		return // with "build up and drop by itself" off, nothing interrupts
	}
	a := &c.auto
	db := func(v float64) float64 { return 20 * math.Log10(math.Max(v, 1e-6)) }
	span := 8 + 0.14*float64(a.sensitivity)
	jump := (db(a.fast) - db(math.Max(a.slow, 1e-4))) / span
	loud := a.peak > 0 && (db(a.peak)-db(a.fast))/span < 0.3
	if !loud {
		k.loudSince = time.Time{}
	} else if k.loudSince.IsZero() {
		k.loudSince = now
	}
	switch {
	case jump > 0.35 && loud && k.section != secDrop && now.Sub(k.dropAt) > 8*time.Second,
		k.section == secBreak && k.micBreak && loud && now.Sub(k.loudSince) > 1500*time.Millisecond:
		k.micBreak = false
		c.clubDrop(math.Round(k.pos), now)
	case k.section == secGroove && jump < -0.3 && now.Sub(k.dropAt) > 8*time.Second:
		k.section, k.secStart, k.micBreak = secBreak, k.pos, true
	}
}

// clubRole sorts a light into the part it plays: the spider, the wash
// (any other color light) or the spots (lights that move).
func clubRole(f fixture.Fixture) string {
	switch {
	case f.Profile == "spider-10ch":
		return "spider"
	case f.HasColor() && f.Profile != UplightProfile:
		return "wash"
	case moves(f):
		return "spots"
	}
	return ""
}

// clubColor is what a color light does in one frame.
type clubColor struct {
	rgb          [3]uint8
	level        float64
	white, uv, a uint8
}

// clubSpot is what the spots do in one frame.
type clubSpot struct {
	level float64
	x, y  float64 // -1..1 around where they are aimed
	amp   float64 // 0-1 of the largest move
	spin  int     // pattern spin value, -1 leaves it
}

type clubFrame struct {
	wash, spider clubColor
	spots        clubSpot
}

// applyClub runs the beat show on the patch copy. Called with mu held,
// after the programs.
func (c *Controller) applyClub(fixtures []fixture.Fixture, now time.Time) {
	if c.club == nil {
		return
	}
	c.clubTick(now)
	fr := c.club.frame()
	for i := range fixtures {
		f := fixtures[i]
		if !f.Enabled {
			continue
		}
		role := clubRole(f)
		if role == "" {
			continue
		}
		f.Values = append(fixture.Values(nil), f.Values...)
		switch role {
		case "spots":
			s := fr.spots
			if d := f.Find(fixture.Dimmer); d >= 0 {
				f.Values[d] = scale8(255, s.level)
			} else {
				f.Brightness = int(math.Round(float64(f.Brightness) * clampF(s.level, 0, 1)))
			}
			if g := f.Find(fixture.Gobo); g >= 0 && s.spin >= 0 {
				f.Values[g] = uint8(s.spin)
			}
			moveValues(&f, clampF(s.x, -1, 1), clampF(s.y, -1, 1), clampF(s.amp, 0, 1)*110)
		default:
			cc := fr.wash
			if role == "spider" {
				cc = fr.spider
			}
			setRGB(&f, scale8(cc.rgb[0], cc.level), scale8(cc.rgb[1], cc.level), scale8(cc.rgb[2], cc.level))
			setExtras(&f, cc.a, cc.uv, cc.white, cc.level)
		}
		fixtures[i] = f
	}
}

// frame works out the whole rig for the current beat position.
func (k *club) frame() clubFrame {
	rel := k.pos - k.origin
	phrase := math.Floor(rel / beatsPerPhrase)
	inPhrase := rel - phrase*beatsPerPhrase
	bar := math.Floor(inPhrase / beatsPerBar)
	beatF := inPhrase - bar*beatsPerBar // 0-4 in the bar
	beat := math.Floor(beatF)
	frac := beatF - beat

	pal := Palettes[clubPalettes[int(math.Mod(math.Mod(phrase, 6)+6, 6))]].Colors
	if k.colors >= 0 && k.colors < len(Palettes) {
		pal = Palettes[k.colors].Colors
	}
	col := func(i float64) [3]uint8 {
		n := float64(len(pal))
		return pal[int(math.Mod(math.Mod(math.Floor(i), n)+n, n))]
	}
	t := beatTime{pos: k.pos, rel: rel, phrase: phrase, bar: bar, beat: beat, frac: frac, beatF: beatF}

	nf := k.noFlash || oneColorMode(k.mode)
	one := oneColorMode(k.mode)
	var fr clubFrame
	switch k.section {
	case secBuild:
		fr = buildFrame(t, col, clampF((k.pos-k.secStart)/math.Max(k.secLen, 1), 0, 1), k.secLen, nf, one)
	case secBreak:
		fr = breakFrame(t, col)
	default:
		hype := k.section == secDrop
		fr = modeFrame(k.mode, t, col, hype, nf)
		if hype && nf {
			if since := k.pos - k.secStart; since < 1 {
				// the hit without a flash: a new color slams in at full
				c := clubColor{rgb: col(t.phrase*3 + 2), level: 1}
				fr.wash, fr.spider = c, c
				fr.spots.level = 1
			}
		} else if hype {
			since := k.pos - k.secStart
			if since < 1 {
				// the hit: everything white and open for a beat
				w := clubColor{rgb: [3]uint8{255, 255, 255}, level: 1, white: 255}
				fr.wash, fr.spider = w, w
				fr.spots.level = 1
			} else if since < 2 && math.Mod(since*4, 1) > 0.5 {
				fr.wash.level, fr.spider.level, fr.spots.level = 0, 0, 0 // strobe out of the hit
			}
			fr.spots.spin = 200
		} else if inPhrase < 0.25 && rel >= 0 && !nf {
			// a crash on the first beat of every phrase
			fr.spider = clubColor{rgb: [3]uint8{255, 255, 255}, level: 1, white: 255}
		}
	}

	// the pump slider: everything dips and swells with the kick
	if k.pump > 0 && k.section != secBuild {
		p := 1 - k.pump/100*(1-pumpCurve(frac))
		fr.wash.level *= p
		fr.spider.level *= p
		fr.spots.level *= 0.4 + 0.6*p
	}
	return fr
}

type beatTime struct {
	pos, rel, phrase, bar, beat, frac, beatF float64
}

// kick is a sharp hit on the beat that dies away.
func kick(frac, sharp float64) float64 { return math.Exp(-frac * sharp) }

// pumpCurve is how bright the lights are through a beat when they pump: full
// on the kick, ducking down, then swelling back for the next one.
func pumpCurve(frac float64) float64 {
	return 0.06 + 0.94*hardPump(frac)
}

// hardPump is a real pump: full the instant the kick lands, down to dark by
// the middle of the beat and held dark until the next kick, so each beat
// reads as a clear punch instead of a smooth wobble.
func hardPump(frac float64) float64 {
	if frac >= 0.5 {
		return 0
	}
	x := 1 - frac/0.5
	return x * x
}

func whiteMix(c [3]uint8, t float64) [3]uint8 {
	return mixRGB(c, [3]uint8{255, 255, 255}, clampF(t, 0, 1))
}

// modeFrame is the routine itself. hype is the busiest version, for the
// phrase after a drop.
func modeFrame(mode string, t beatTime, col func(float64) [3]uint8, hype, nf bool) clubFrame {
	var fr clubFrame
	fr.spots.spin = -1
	h := b2f(hype)
	white := clubColor{rgb: [3]uint8{255, 255, 255}, level: 1, white: 255}
	switch mode {
	case "hits":
		// one color for the whole rig, a new one every beat (every half
		// beat after a drop), hitting at full and dying away
		rate := 1 + h
		step := math.Floor(t.rel * rate)
		f := t.rel*rate - step
		lv := 0.04 + 0.96*kick(f, 2.8)
		c := clubColor{rgb: col(step), level: lv}
		fr.wash, fr.spider = c, c
		fr.spots = clubSpot{level: 0.3 + 0.7*kick(f, 3), x: math.Sin(math.Pi * t.rel / 4), y: 0.6 - 1.2*kick(t.frac, 4), amp: 0.35, spin: -1}
	case "colorpump":
		// the build-up's pump, held steady: a new color slams in on every
		// beat (every half beat after a drop) and dies away to almost dark,
		// with the spots circling
		rate := 1 + h
		step := math.Floor(t.rel * rate)
		f := t.rel*rate - step
		lv := 0.06 + 0.94*kick(f, 5)
		c := clubColor{rgb: col(step), level: lv}
		fr.wash, fr.spider = c, c
		a := 2 * math.Pi * t.rel / 4
		fr.spots = clubSpot{level: lv, x: math.Cos(a), y: math.Sin(a), amp: 0.4, spin: -1}
	case "swell":
		// the color swells up through the bar, then cuts to the next on the 1
		span := 4 / (1 + h)
		x := math.Mod(t.beatF, span) / span
		n := math.Floor(t.rel / span)
		lv := 0.02 + 0.98*math.Pow(x, 1.6)
		c := clubColor{rgb: col(n), level: lv}
		fr.wash, fr.spider = c, c
		fr.spots = clubSpot{level: 0.2 + 0.8*x, x: math.Sin(math.Pi * n / 2), y: 0.8 - 1.6*x, amp: 0.4, spin: -1}
	case "snap":
		// solid color at full, snapping to a new one every beat
		rate := 1 + h
		step := math.Floor(t.rel * rate)
		c := clubColor{rgb: col(step), level: 1}
		fr.wash, fr.spider = c, c
		corners := [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
		cn := corners[int(math.Mod(t.bar, 4))]
		fr.spots = clubSpot{level: 0.7 + 0.3*kick(t.frac, 4), x: cn[0], y: cn[1], amp: 0.25, spin: -1}
	case "pump":
		rate := 1 + h // eighth notes after a drop
		f := math.Mod(t.beatF*rate, 1)
		fr.wash = clubColor{rgb: col(t.bar / 2), level: pumpCurve(f)}
		// the spider breathes the other way, so the room never goes flat
		fr.spider = clubColor{rgb: col(t.bar/2 + 1), level: 0.2 + 0.8*(1-kick(t.frac, 3))*b2f(t.frac > 0.05)}
		if hype && !nf && t.frac > 0.5 && t.frac < 0.62 {
			fr.spider = white
		}
		fr.spots = clubSpot{level: 0.35 + 0.65*kick(f, 4), x: math.Sin(math.Pi * t.rel / 8), y: 0.7 - 1.2*kick(t.frac, 5),
			amp: 0.35 + 0.2*h, spin: -1}
	case "four":
		fr.wash = clubColor{rgb: col(t.bar), level: 0.1 + 0.9*kick(t.frac, 6)*b2f(int(t.beat)%2 == 0)}
		fr.spider = clubColor{rgb: col(t.bar + 1), level: 0.1 + 0.9*kick(t.frac, 6)*b2f(int(t.beat)%2 == 1)}
		if hype {
			fr.wash.level = math.Max(fr.wash.level, 0.1+0.9*kick(t.frac, 6))
			if !nf && t.frac > 0.5 && t.frac < 0.6 {
				fr.spider = white
			}
		}
		// the spots jump around four corners, one per beat
		corners := [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
		cn := corners[int(t.beat)%4]
		fr.spots = clubSpot{level: 0.3 + 0.7*kick(t.frac, 5), x: cn[0], y: cn[1], amp: 0.25 + 0.1*h, spin: -1}
	case "pingpong":
		rate := 1 + h
		step := math.Floor(t.rel * rate)
		f := t.rel*rate - step
		side := int(math.Mod(math.Mod(step, 2)+2, 2))
		c1, c2 := col(t.bar), col(t.bar+2)
		on := clubColor{rgb: c1, level: 0.25 + 0.75*kick(f, 3)}
		off := clubColor{rgb: c2, level: 0.12}
		if side == 0 {
			fr.wash, fr.spider = on, off
		} else {
			fr.wash, fr.spider = off, on
		}
		// a smooth swing that arrives on each side on the beat
		x := -math.Cos(math.Pi * t.rel * rate)
		fr.spots = clubSpot{level: 0.5 + 0.5*kick(f, 3), x: x, y: -0.3, amp: 0.45 + 0.15*h, spin: -1}
	case "rave":
		rate := 2 + 2*h // color jumps per beat
		j := math.Floor(t.rel * rate)
		fr.wash = clubColor{rgb: col(j*3 + t.bar), level: 1}
		fr.spider = clubColor{rgb: col(t.bar + 1), level: 0.35}
		if nf {
			fr.spider.level = 0.2 + 0.8*kick(math.Mod(t.frac+0.5, 1), 4) // a color push on the off-beat instead
		} else if t.frac >= 0.5 && t.frac < 0.62 || hype && t.frac < 0.08 {
			fr.spider = white
		}
		// a sixteenth-note roll on the last beat of every fourth bar
		if int(t.bar)%4 == 3 && t.beat == 3 && !nf {
			on := math.Mod(t.frac*4, 1) < 0.5
			fr.wash.level, fr.spider.level = b2f(on), b2f(on)
			fr.spider.rgb, fr.spider.white = [3]uint8{255, 255, 255}, 255
		}
		a := 2 * math.Pi * t.beatF / 4 * (1 + h)
		fr.spots = clubSpot{level: 0.6 + 0.4*kick(t.frac, 4), x: math.Cos(a), y: math.Sin(a), amp: 0.4 + 0.2*h, spin: -1}
	case "callanswer":
		who := int(t.bar) % 4
		hit := 0.15 + 0.85*kick(t.frac, 4)
		dim := 0.08
		fr.wash = clubColor{rgb: col(t.bar), level: dim}
		fr.spider = clubColor{rgb: col(t.bar + 1), level: dim}
		fr.spots = clubSpot{level: 0.25, y: -0.2, amp: 0.4, spin: -1}
		switch who {
		case 0:
			fr.wash.level = hit
		case 1:
			fr.spider.level = hit
		case 2:
			a := 2 * math.Pi * t.beatF / 4
			fr.spots = clubSpot{level: 1, x: math.Cos(a), y: math.Sin(a), amp: 0.45, spin: -1}
		case 3:
			f := math.Mod(t.beatF*2, 1) // everyone on eighth notes
			k8 := 0.15 + 0.85*kick(f, 5)
			fr.wash.level, fr.spider.level = k8, k8
			fr.spots.level = k8
			fr.spots.x = b2f(math.Mod(t.beatF, 2) < 1)*2 - 1
		}
		if hype && who != 3 {
			fr.wash.level = math.Max(fr.wash.level, 0.35*hit)
			fr.spider.level = math.Max(fr.spider.level, 0.35*hit)
		}
	case "groove":
		x := t.rel / 4 // one color per bar, fading into the next
		c := mixRGB(col(x), col(x+1), smooth(x-math.Floor(x)))
		bump := 0.55 + 0.45*kick(t.frac, 3)*b2f(int(t.beat)%2 == 0 || hype)
		fr.wash = clubColor{rgb: c, level: bump}
		x2 := x + 0.5
		fr.spider = clubColor{rgb: mixRGB(col(x2+1), col(x2+2), smooth(x2-math.Floor(x2))), level: 0.45 + 0.25*math.Sin(math.Pi*t.rel/2)}
		a := 2 * math.Pi * t.rel / 16 * (1 + h)
		fr.spots = clubSpot{level: 0.7 + 0.3*kick(t.frac, 3), x: math.Sin(a), y: math.Sin(2 * a), amp: 0.4, spin: -1}
	}
	return fr
}

func smooth(t float64) float64 { t = clampF(t, 0, 1); return t * t * (3 - 2*t) }

// buildFrame is the build-up, the same for every routine: the hits double
// from quarter notes to eighths to sixteenths, the lights get brighter and
// whiter and the spots rise and spin faster, then a moment of dark right
// before the drop.
func buildFrame(t beatTime, col func(float64) [3]uint8, p, length float64, nf, one bool) clubFrame {
	var fr clubFrame
	rate := 1.0
	switch {
	case p >= 0.875:
		rate = 4
	case p >= 0.75:
		rate = 2
	case p >= 0.5 && length >= 16:
		rate = 2
	}
	if length <= 8 && p >= 0.5 {
		rate = 4
	}
	f := math.Mod(t.beatF*rate, 1)
	floor := 0.05 + 0.35*p
	hit := floor + (1-floor)*kick(f, 4+4*p)
	c := whiteMix(col(t.bar), p*p*0.8)
	c2 := whiteMix(col(t.bar+1), p*p*0.8)
	fr.wash = clubColor{rgb: c, level: hit}
	fr.spider = clubColor{rgb: c2, level: hit, white: uint8(200 * p * p)}
	if nf {
		// no whitening: the colors change faster as it builds instead
		c = col(math.Floor(t.rel * rate / 2))
		c2 = c
		if !one {
			c2 = col(math.Floor(t.rel*rate/2) + 1)
		}
		fr.wash = clubColor{rgb: c, level: hit}
		fr.spider = clubColor{rgb: c2, level: hit}
	}
	a := 2 * math.Pi * t.rel / 4 * (1 + 3*p) // the circle speeds up
	fr.spots = clubSpot{level: hit, x: math.Cos(a) * (1 - 0.6*p), y: math.Sin(a)*(1-0.6*p) - p, amp: 0.4, spin: -1}
	// the gap: dark for the last half beat
	if length >= 4 && p*length >= length-0.5 {
		fr.wash.level, fr.spider.level, fr.spots.level = 0, 0, 0
	}
	return fr
}

// breakFrame is the calm part: slow fades, the spots drifting, one soft
// bump a bar so the beat is still there.
func breakFrame(t beatTime, col func(float64) [3]uint8) clubFrame {
	var fr clubFrame
	x := t.rel / 8
	c := mixRGB(col(x), col(x+1), smooth(x-math.Floor(x)))
	bump := 0.3 + 0.2*kick(t.beatF, 1.5)
	fr.wash = clubColor{rgb: c, level: bump}
	fr.spider = clubColor{rgb: col(x + 2), level: 0.15}
	a := 2 * math.Pi * t.rel / 32
	fr.spots = clubSpot{level: 0.6, x: math.Sin(a), y: 0.3 * math.Sin(2*a), amp: 0.5, spin: -1}
	return fr
}

// clubState must be called with mu held.
func (c *Controller) clubState() ClubState {
	s := ClubState{Mode: "pump", Colors: -1, AutoBuild: true, BuildBars: 4, Feel: 1, Section: "", Modes: ClubModes}
	now := c.now()
	s.BPM = math.Round(c.clubBPM(now))
	k := c.club
	if k == nil {
		return s
	}
	s.On, s.Mode, s.Colors, s.AutoBuild, s.BuildBars, s.Feel, s.Pump, s.Section =
		true, k.mode, k.colors, k.autoBuild, k.buildBars, k.feel, k.pump, k.section
	s.NoFlash = k.noFlash || oneColorMode(k.mode)
	s.BPM = math.Round(c.clubBPM(now) * k.feel)
	s.Locked = c.beatLive(now)
	rel := k.pos - k.origin
	in := math.Mod(math.Mod(rel, beatsPerPhrase)+beatsPerPhrase, beatsPerPhrase)
	s.Bar = int(in / beatsPerBar)
	s.Beat = int(math.Mod(in, beatsPerBar))
	s.Phase = math.Round(in*1000) / 1000
	if k.section == secBuild {
		s.Progress = math.Round(clampF((k.pos-k.secStart)/math.Max(k.secLen, 1), 0, 1)*100) / 100
		s.BuildFrom = math.Max(0, beatsPerPhrase-k.secLen)
	}
	return s
}

// oneColorMode is true for the routines that keep the whole rig in one
// color with no white flashes or strobing.
func oneColorMode(mode string) bool {
	switch mode {
	case "hits", "colorpump", "swell", "snap":
		return true
	}
	return false
}
