package controller

import (
	"math"
	"sort"
	"time"

	"github.com/dvnley/sonar-dmx-controller/internal/fixture"
)

// Locked lights stay exactly as they are while the show runs: looks, Auto,
// the schedule, the beat show, effects, movement, flash, strobe and the
// Master slider all pass them by. Their own controls (aim, color, brightness,
// the channel sliders) still work, and Blackout and "Lights off" still turn
// them off. Danley asked for this mostly for the spots, so they can stay
// pointed at one place while the colors party.

// SetLock locks or unlocks the listed lights. Locking keeps what the light is
// showing right now, mid-effect included.
func (c *Controller) SetLock(targets []int, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	idx, err := c.indexes(targets)
	if err != nil {
		return err
	}
	locked := c.lockedSet()
	for _, i := range idx {
		if on == locked[i] {
			continue
		}
		if on {
			c.bakeLive(i)
			locked[i] = true
		} else {
			delete(locked, i)
		}
	}
	if on {
		c.removeFromRuns(idx)
		c.dropMoves(idx)
	}
	c.cfg.Locked = c.cfg.Locked[:0]
	for i := range locked {
		c.cfg.Locked = append(c.cfg.Locked, i)
	}
	sort.Ints(c.cfg.Locked)
	if len(c.cfg.Locked) == 0 {
		c.cfg.Locked = nil
	}
	c.changed()
	return nil
}

// bakeLive must be called with mu held: it makes what light i shows right now
// its own settings, so locking it changes nothing you can see.
func (c *Controller) bakeLive(i int) {
	f := &c.cfg.Fixtures[i]
	if i < len(c.live) && len(c.live[i].Values) == len(f.Values) {
		copy(f.Values, c.live[i].Values)
		f.Enabled = c.live[i].Enabled
		f.Brightness = c.live[i].Brightness
	}
	// it won't follow the Master slider any more, so keep its brightness
	f.Brightness = int(math.Round(float64(f.Brightness) * float64(c.cfg.Master) / 100))
	delete(c.fades, i)
}

// lockedSet must be called with mu held.
func (c *Controller) lockedSet() map[int]bool {
	out := map[int]bool{}
	for _, i := range c.cfg.Locked {
		if i >= 0 && i < len(c.cfg.Fixtures) {
			out[i] = true
		}
	}
	return out
}

// isLocked must be called with mu held.
func (c *Controller) isLocked(i int) bool {
	for _, j := range c.cfg.Locked {
		if j == i {
			return true
		}
	}
	return false
}

// unlockedOnly drops locked lights from idx. Called with mu held.
func (c *Controller) unlockedOnly(idx []int) []int {
	if len(c.cfg.Locked) == 0 {
		return idx
	}
	var out []int
	for _, i := range idx {
		if !c.isLocked(i) {
			out = append(out, i)
		}
	}
	return out
}

// applyLocks puts locked lights back to their own settings after the show
// has had its go, and folds Master and the strobe into the other lights so
// the locked ones are free of both. Called with mu held.
func (c *Controller) applyLocks(fixtures []fixture.Fixture, out fixture.Output, now time.Time) ([]fixture.Fixture, fixture.Output) {
	locked := c.lockedSet()
	if len(locked) == 0 {
		return fixtures, out
	}
	res := make([]fixture.Fixture, len(fixtures))
	for i, f := range fixtures {
		if locked[i] && i < len(c.cfg.Fixtures) {
			f = c.cfg.Fixtures[i]
			f.Values = c.shownValues(i, now)
			if c.dark {
				f.Enabled = false // "Lights off" from the schedule
			}
		} else {
			if out.Blackout {
				f.Enabled = false
			}
			f.Brightness = int(math.Round(float64(f.Brightness) * float64(out.Master) / 100))
		}
		res[i] = f
	}
	return res, fixture.Output{Master: 100, Blackout: c.blackout}
}
