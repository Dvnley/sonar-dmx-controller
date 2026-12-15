package controller

import (
	"math"
	"time"
)

// The Waveform effect colors the lights the way Serato colors its waveform:
// bass is red, mids are green and highs are blue. The browser on the Mac
// listens with the mic and sends how strong each of the three bands is about
// twenty times a second; a kick drum turns the lights red, vocals and synths
// green, hi-hats and cymbals blue, and a full mix comes out near white.

type micBands struct {
	bass, mid, high float64 // 0-1, as the browser sent them
	at              time.Time
}

// MicBands takes a band report from the mic (each 0-1).
func (c *Controller) MicBands(bass, mid, high float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bands = micBands{clampF(bass, 0, 1), clampF(mid, 0, 1), clampF(high, 0, 1), c.now()}
}

// bandsLive must be called with mu held.
func (c *Controller) bandsLive(now time.Time) bool {
	return !c.bands.at.IsZero() && now.Sub(c.bands.at) < 2*time.Second
}

// waveformColor must be called with mu held. Fixture k of n; Size spreads
// the colors so some lights lean to the bass and others to the highs.
func (c *Controller) waveformColor(r *ProgramRun, now time.Time, k, n int) ([3]uint8, float64) {
	if !c.bandsLive(now) {
		// not hearing anything: a slow dim purple drift, so it's not dark
		x := 0.5 + 0.5*math.Sin(2*math.Pi*float64(now.UnixMilli())/8000+float64(k))
		return mixRGB([3]uint8{60, 0, 255}, [3]uint8{255, 0, 160}, x), 0.3
	}
	b, m, h := c.bands.bass, c.bands.mid, c.bands.high
	spread := clampF(r.Size, 0, 100) / 100
	if n > 1 && spread > 0 {
		// from the first light to the last: lean from the bass to the highs
		t := float64(k)/float64(n-1)*2 - 1 // -1 .. 1
		b *= 1 - 0.6*spread*math.Max(t, 0)
		h *= 1 - 0.6*spread*math.Max(-t, 0)
	}
	top := math.Max(b, math.Max(m, h))
	if top < 0.02 {
		return [3]uint8{255, 0, 0}, 0.05
	}
	// the strongest band sets the color at full strength; the level follows
	// how loud the strongest band is
	col := [3]uint8{
		uint8(math.Round(255 * math.Pow(b/top, 1.5))),
		uint8(math.Round(255 * math.Pow(m/top, 1.5))),
		uint8(math.Round(255 * math.Pow(h/top, 1.5))),
	}
	return col, 0.15 + 0.85*top
}
