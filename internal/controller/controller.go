// Package controller owns the show state and the 40 Hz Art-Net output loop.
package controller

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dvnley/sonar-dmx-controller/internal/artnet"
	"github.com/dvnley/sonar-dmx-controller/internal/fixture"
)

// Config is what gets saved to disk.
type Config struct {
	TargetIP string            `json:"target_ip"`
	FPS      int               `json:"fps"`
	Master   int               `json:"master"` // 0-100
	Fixtures []fixture.Fixture `json:"fixtures"`
	// RemotePIN guards the UI when it is opened from another device (the
	// iPad). It is made once and kept so the iPad stays signed in.
	RemotePIN string  `json:"remote_pin,omitempty"`
	Scenes    []Scene `json:"scenes,omitempty"`
	// CustomProfiles are fixture presets made in the app.
	CustomProfiles []fixture.Profile `json:"custom_profiles,omitempty"`
	// Moods are whole looks the schedule plays at set times.
	Moods    []Mood   `json:"moods,omitempty"`
	Schedule Schedule `json:"schedule"`
	// AimPoints are saved places for the spots to point at.
	AimPoints []AimPoint `json:"aim_points,omitempty"`
	// AutoOn keeps Auto running after a restart.
	AutoOn bool `json:"auto_on,omitempty"`
	// HolidayLooks is set once the holiday looks have been offered, so
	// deleting one doesn't bring it back.
	HolidayLooks    bool `json:"holiday_looks,omitempty"`
	AutoSensitivity *int `json:"auto_sensitivity,omitempty"`
	// Locked lights (patch indexes) stay as they are while the show runs.
	Locked []int `json:"locked,omitempty"`
}

// UplightProfile is the fixture the v0.2 "fixed 6-slot" API fields refer to.
const UplightProfile = "freedom-flex-h4-ip"

// DefaultConfig is Danley's rig: gobo spots at 1, the Chauvet washes at 17
// and the spider washes at 34, all on universe 0. Fixtures of one type share
// an address, so one patch entry drives them all. The Freedom Flex uplights
// are not in it: Danley doesn't use them and their addresses overlap.
func DefaultConfig() Config {
	cfg := Config{TargetIP: "2.0.0.1", FPS: 40, Master: 100}
	cfg.Fixtures = append(cfg.Fixtures, RigFixtures()...)
	return cfg
}

// RigFixtures is the patch of DefaultConfig.
func RigFixtures() []fixture.Fixture {
	// Start in a color, so the lights show something the moment they are
	// connected: blue wash, white spider.
	wash, _ := fixture.New("Chauvet wash", "wash-fx", "3CH", 0, 17)
	wash.Set(fixture.Blue, 255)
	spot, _ := fixture.New("Spots", "gobo-spot-11ch", "", 0, 1)
	spider, _ := fixture.New("Spider", "spider-10ch", "", 0, 34)
	spider.Set(fixture.White, 255)
	return []fixture.Fixture{wash, spot, spider}
}

// Sender is the Art-Net side, an interface so tests can capture frames.
type Sender interface {
	SendDmx(target string, universe int, data []byte) error
	Poll(addrs ...string) error
	Seen(ip string, window time.Duration) bool
	Nodes() []artnet.Node
}

// Controller is safe for concurrent use.
type Controller struct {
	mu       sync.Mutex
	cfg      Config
	path     string
	blackout bool
	testFrom time.Time
	sweep    *Sweep
	manual   map[int]map[int]uint8 // hand faders: universe -> channel -> value
	auto     autoState
	bands    micBands
	// tools
	flashColor string
	hitLocked  string // the held color stays on after letting go
	undo       *Mood
	checkFrom  time.Time
	sendErr    string
	saveT      *time.Timer

	fades        map[int]*fade
	flashUntil   time.Time
	strobeHz     float64
	rainbowSec   float64
	rainbowStart time.Time
	strobeStart  time.Time
	flashOnly    map[int]bool // nil: flash everything
	runs         []*ProgramRun
	moves        []*MoveRun
	showSpeed    float64
	showMusic    bool
	showSpeedSet bool
	live         []fixture.Fixture // last look sent, for the UI
	beats        BeatClock
	xfade        *crossfade // mood crossfade
	cycle        *cycle     // moving mood
	club         *club      // beat show
	pulse        float64    // beat pulse of a still mood
	playingID    string
	dark         bool   // fading to "Lights off"
	playing      string // last mood played
	moodByHand   bool
	schedKey     string // the schedule time last played
	started      bool

	Net       Sender
	BoundPort bool
	now       func() time.Time
}

const testStep = time.Second

var testColors = []string{"red", "green", "blue", "white"}

// New loads the config at path, or starts from DefaultConfig if it is missing.
func New(path string, sender Sender) (*Controller, error) {
	c := &Controller{cfg: DefaultConfig(), path: path, Net: sender, now: time.Now, fades: map[int]*fade{}}
	c.auto.sensitivity = 50
	if path != "" {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			var cfg Config
			if err := json.Unmarshal(data, &cfg); err != nil {
				return nil, fmt.Errorf("read %s: %w", path, err)
			}
			c.cfg = cfg
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		}
	}
	c.normalize()
	c.addHolidayLooksOnce()
	if s := c.cfg.AutoSensitivity; s != nil {
		c.auto.sensitivity = clamp(*s, 0, 100)
	}
	return c, nil
}

func (c *Controller) normalize() {
	if c.cfg.FPS <= 0 || c.cfg.FPS > 44 {
		c.cfg.FPS = 40
	}
	if c.cfg.TargetIP == "" {
		c.cfg.TargetIP = "2.0.0.1"
	}
	c.cfg.Master = clamp(c.cfg.Master, 0, 100)
	for i := range c.cfg.Fixtures {
		f := &c.cfg.Fixtures[i]
		// The spots turned out to be 10CH with the color wheel on 9 and the
		// pattern spin on 10; patches saved with the first 11CH guess move
		// over, keeping their values by channel type.
		if f.Profile == "gobo-spot-11ch" && f.Mode == "11CH" {
			p, _ := fixture.FindProfile(f.Profile)
			f.Remap(p.Modes[0].Channels)
			f.Mode = p.Modes[0].Name
		}
		// The spider's first channel map was a guess (bars on 1-2, RGBW on
		// 5-8); the rig check found the colors on 2-7.
		if f.Profile == "spider-10ch" && len(f.Channels) == 10 && f.Channels[0].Type == fixture.Tilt {
			p, _ := fixture.FindProfile(f.Profile)
			f.Remap(p.Modes[0].Channels)
		}
		f.Normalize()
	}
	c.dropUplights()
}

// dropUplights must be called with mu held. Patches saved before the
// uplights were taken out still have six of them, switched off, at addresses
// that overlap the spots, wash and spider. They are removed (unless they are
// the only lights), and saved looks are renumbered so they still fit.
func (c *Controller) dropUplights() {
	keep := map[int]int{} // old patch index -> new
	var fixtures []fixture.Fixture
	for i, f := range c.cfg.Fixtures {
		if f.Profile == UplightProfile {
			continue
		}
		keep[i] = len(fixtures)
		fixtures = append(fixtures, f)
	}
	if len(fixtures) == len(c.cfg.Fixtures) || len(fixtures) == 0 {
		return
	}
	c.cfg.Fixtures = fixtures
	look := func(in []SceneFixture) []SceneFixture {
		var out []SceneFixture
		for i, sf := range in {
			if _, ok := keep[i]; ok {
				out = append(out, sf)
			}
		}
		return out
	}
	idx := func(in []int) []int {
		var out []int
		for _, i := range in {
			if j, ok := keep[i]; ok {
				out = append(out, j)
			}
		}
		return out
	}
	for i := range c.cfg.Scenes {
		c.cfg.Scenes[i].Fixtures = look(c.cfg.Scenes[i].Fixtures)
	}
	for i := range c.cfg.Moods {
		m := &c.cfg.Moods[i]
		m.Fixtures = look(m.Fixtures)
		for j := range m.Points {
			m.Points[j].Fixtures = look(m.Points[j].Fixtures)
		}
		var runs []ProgramRun
		for _, r := range m.Runs {
			if r.Fixtures = idx(r.Fixtures); len(r.Fixtures) > 0 {
				runs = append(runs, r)
			}
		}
		m.Runs = runs
		var moves []MoveRun
		for _, r := range m.Moves {
			if r.Fixtures = idx(r.Fixtures); len(r.Fixtures) > 0 {
				moves = append(moves, r)
			}
		}
		m.Moves = moves
	}
	c.changed()
}

// changed must be called with mu held after any edit worth saving.
// Saves are debounced so dragging a fader does not hammer the disk.
func (c *Controller) changed() {
	if c.path == "" {
		return
	}
	if c.saveT != nil {
		c.saveT.Stop()
	}
	c.saveT = time.AfterFunc(300*time.Millisecond, func() { _ = c.Save() })
}

// TargetIP is the AN2's address.
func (c *Controller) TargetIP() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg.TargetIP
}

// RemotePIN returns the PIN for remote devices, creating a 6-digit one the
// first time.
func (c *Controller) RemotePIN() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.RemotePIN == "" {
		n, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			n = big.NewInt(time.Now().UnixNano() % 1000000)
		}
		c.cfg.RemotePIN = fmt.Sprintf("%06d", n.Int64())
		c.changed()
	}
	return c.cfg.RemotePIN
}

// Save writes the config to disk now.
func (c *Controller) Save() error {
	c.mu.Lock()
	data, err := json.MarshalIndent(c.cfg, "", "  ")
	path := c.path
	c.mu.Unlock()
	if err != nil || path == "" {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Run sends frames at the configured rate and polls for nodes until ctx ends.
func (c *Controller) Run(ctx context.Context) {
	c.mu.Lock()
	fps := c.cfg.FPS
	c.mu.Unlock()
	tick := time.NewTicker(time.Second / time.Duration(fps))
	poll := time.NewTicker(3 * time.Second)
	sched := time.NewTicker(time.Second)
	auto := time.NewTicker(250 * time.Millisecond)
	defer auto.Stop()
	defer tick.Stop()
	defer poll.Stop()
	defer sched.Stop()
	c.CheckSchedule()
	c.mu.Lock()
	if c.cfg.AutoOn && !c.auto.on {
		c.autoStart(c.now()) // it was on when the app stopped
	}
	c.mu.Unlock()
	c.Poll()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.sendFrames()
		case <-poll.C:
			c.Poll()
		case <-sched.C:
			c.CheckSchedule()
		case <-auto.C:
			c.autoTick()
		}
	}
}

func (c *Controller) sendFrames() {
	c.mu.Lock()
	target := c.cfg.TargetIP
	frames := c.frames()
	c.mu.Unlock()
	var errs []string
	for uni, data := range frames {
		if err := c.Net.SendDmx(target, uni, data); err != nil {
			errs = append(errs, err.Error())
		}
	}
	c.mu.Lock()
	c.sendErr = strings.Join(errs, "; ")
	c.mu.Unlock()
}

// Poll sends ArtPoll to the target and to the broadcast of its subnet.
func (c *Controller) Poll() {
	c.mu.Lock()
	target := c.cfg.TargetIP
	c.mu.Unlock()
	addrs := []string{target}
	if n := artnet.RouteFor(target, artnet.LocalIPv4s()); n != nil {
		addrs = append(addrs, artnet.Broadcast(n))
	}
	_ = c.Net.Poll(addrs...)
}

// Frames returns what would be sent right now, keyed by universe.
func (c *Controller) Frames() map[int][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frames()
}

func (c *Controller) frames() map[int][]byte {
	now := c.now()
	if c.sweep != nil {
		i, _ := c.sweep.current(now)
		if i >= 0 {
			frames := map[int][]byte{}
			for _, u := range fixture.Universes(c.cfg.Fixtures) {
				frames[u] = make([]byte, 512)
			}
			frames[c.sweep.Universe] = c.sweep.frame(i)
			return frames
		}
		c.sweep = nil
	}
	fixtures, out := c.performLook(now)
	fixtures, out = c.applyLocks(fixtures, out, now)
	c.live = fixtures
	if st, _, _ := c.checkNow(now); st != nil {
		fixtures, out = checkLook(fixtures, st), fixture.Output{Master: 100}
	}
	if phase := c.testPhase(now); phase >= 0 {
		fixtures = testLook(fixtures, testColors[phase])
		out = fixture.Output{Master: 100}
	}
	frames := fixture.Render(fixtures, out)
	c.applyManual(frames)
	return frames
}

func (c *Controller) testPhase(now time.Time) int {
	if c.testFrom.IsZero() {
		return -1
	}
	p := int(now.Sub(c.testFrom) / testStep)
	if p >= len(testColors) {
		c.testFrom = time.Time{}
		return -1
	}
	return p
}

// testLook copies the patch with every color fixture at full in one color.
func testLook(src []fixture.Fixture, color string) []fixture.Fixture {
	out := make([]fixture.Fixture, len(src))
	for i, f := range src {
		f.Values = append(fixture.Values(nil), f.Values...)
		f.Brightness = 100
		if f.HasColor() {
			for j, ch := range f.Channels {
				if ch.Type.IsColor() {
					f.Values[j] = 0
				}
			}
			switch color {
			case "red":
				f.Set(fixture.Red, 255)
			case "green":
				f.Set(fixture.Green, 255)
			case "blue":
				f.Set(fixture.Blue, 255)
			case "uv":
				if !f.Set(fixture.UV, 255) {
					f.Set(fixture.Red, 120)
					f.Set(fixture.Blue, 255)
				}
			case "amber":
				if !f.Set(fixture.Amber, 255) {
					f.Set(fixture.Red, 255)
					f.Set(fixture.Green, 110)
				}
			case "orange":
				f.Set(fixture.Red, 255)
				f.Set(fixture.Green, 80)
			case "yellow":
				f.Set(fixture.Red, 255)
				f.Set(fixture.Green, 200)
			case "cyan":
				f.Set(fixture.Green, 255)
				f.Set(fixture.Blue, 255)
			case "purple":
				f.Set(fixture.Red, 130)
				f.Set(fixture.Blue, 255)
			case "pink":
				f.Set(fixture.Red, 255)
				f.Set(fixture.Blue, 150)
			case "white":
				if !f.Set(fixture.White, 255) {
					f.Set(fixture.Red, 255)
					f.Set(fixture.Green, 255)
					f.Set(fixture.Blue, 255)
				}
			}
			f.Set(fixture.Dimmer, 255)
		}
		out[i] = f
	}
	return out
}

// FixtureView is a fixture as the API reports it.
type FixtureView struct {
	Index       int    `json:"index"`
	End         int    `json:"end"`
	Kind        string `json:"kind"`
	ProfileName string `json:"profile_name"`
	fixture.Fixture
}

// State is the GET /api/state body. The universe/fixture_mode/addresses/
// names fields keep the v0.2 shape and describe the uplights.
type State struct {
	TargetIP    string                `json:"target_ip"`
	FPS         int                   `json:"fps"`
	Master      int                   `json:"master"`
	Blackout    bool                  `json:"blackout"`
	TestRunning bool                  `json:"test_running"`
	TestColor   string                `json:"test_color,omitempty"`
	Universe    int                   `json:"universe"`
	FixtureMode int                   `json:"fixture_mode"`
	Addresses   []int                 `json:"addresses"`
	Names       []string              `json:"names"`
	Fixtures    []FixtureView         `json:"fixtures"`
	Conflicts   []fixture.Conflict    `json:"conflicts"`
	Sweep       *SweepStatus          `json:"sweep"`
	ConfigPath  string                `json:"config_path"`
	Types       []fixture.ChannelType `json:"channel_types"`
	Perform     PerformState          `json:"perform"`
	Moods       []MoodInfo            `json:"moods"`
	Schedule    ScheduleState         `json:"schedule"`
	Show        ShowState             `json:"show"`
	Faders      FaderState            `json:"faders"`
	Auto        AutoState             `json:"auto"`
	Tools       ToolsState            `json:"tools"`
	Club        ClubState             `json:"club"`
}

// State snapshots everything the UI needs.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	s := State{
		TargetIP: c.cfg.TargetIP, FPS: c.cfg.FPS, Master: c.cfg.Master, Blackout: c.blackout,
		FixtureMode: 6, Addresses: []int{}, Names: []string{}, Fixtures: []FixtureView{},
		Conflicts: fixture.Overlaps(c.cfg.Fixtures), ConfigPath: c.path, Types: fixture.ChannelTypes,
		Perform: c.performState(), Moods: c.moodInfos(), Schedule: c.scheduleState(),
		Show: c.showState(), Faders: c.faderState(), Auto: c.autoInfo(), Tools: c.toolsState(), Club: c.clubState(),
	}
	if s.Conflicts == nil {
		s.Conflicts = []fixture.Conflict{}
	}
	if p := c.testPhase(now); p >= 0 {
		s.TestRunning, s.TestColor = true, testColors[p]
	}
	if c.sweep != nil {
		s.Sweep = c.sweep.status(now)
	}
	first := true
	for i, f := range c.cfg.Fixtures {
		f.Values = append(fixture.Values(nil), f.Values...)
		f.Channels = append([]fixture.Channel(nil), f.Channels...)
		v := FixtureView{Index: i, End: f.End(), Fixture: f, Kind: "color", ProfileName: f.Profile}
		v.Kind = fixture.KindOf(f.Channels)
		if p, ok := c.findProfile(f.Profile); ok {
			v.ProfileName = p.Name
		}
		s.Fixtures = append(s.Fixtures, v)
		if f.Profile == UplightProfile {
			if first {
				s.Universe, first = f.Universe, false
			}
			s.Addresses = append(s.Addresses, f.Address)
			s.Names = append(s.Names, f.Name)
		}
	}
	return s
}

// Diag is the GET /api/diag body.
type Diag struct {
	AN2Online  bool          `json:"an2_online"`
	ArtnetIPOK bool          `json:"artnet_ip_ok"`
	LocalIPs   []string      `json:"local_ips"`
	Target     string        `json:"target"`
	Interface  string        `json:"interface_network,omitempty"`
	BoundPort  bool          `json:"bound_port_6454"`
	Nodes      []artnet.Node `json:"nodes"`
	SendError  string        `json:"send_error,omitempty"`
}

// Diag reports whether the Mac is on the Art-Net subnet and the node answers.
func (c *Controller) Diag() Diag {
	c.mu.Lock()
	target, sendErr := c.cfg.TargetIP, c.sendErr
	c.mu.Unlock()
	locals := artnet.LocalIPv4s()
	d := Diag{
		Target: target, LocalIPs: []string{}, BoundPort: c.BoundPort, SendError: sendErr,
		AN2Online: c.Net.Seen(target, 10*time.Second), Nodes: c.Net.Nodes(),
	}
	for _, n := range locals {
		d.LocalIPs = append(d.LocalIPs, n.IP.String())
	}
	if n := artnet.RouteFor(target, locals); n != nil {
		d.ArtnetIPOK, d.Interface = true, n.String()
	}
	if d.Nodes == nil {
		d.Nodes = []artnet.Node{}
	}
	return d
}

// StartTest runs the red, green, blue, white test once over the color fixtures.
func (c *Controller) StartTest() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.testFrom = c.now()
}

// SetBlackout sets blackout, or toggles it when on is nil.
func (c *Controller) SetBlackout(on *bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dark = false
	if on == nil {
		c.blackout = !c.blackout
	} else {
		c.blackout = *on
	}
	if c.blackout && c.hitLocked != "" {
		// a locked color would otherwise shine through the blackout
		c.flashUntil, c.hitLocked = time.Time{}, ""
	}
	return c.blackout
}

// SetMaster sets the grand master, 0-100.
func (c *Controller) SetMaster(v int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg.Master = clamp(v, 0, 100)
	c.changed()
}

// ColorSet is the /api/color body. Nil fields are left unchanged.
type ColorSet struct {
	R, G, B, A, W, UV, Dimmer *int
	Fade                      float64 // seconds
}

// SetColor applies a color to the listed fixtures (nil = all), fading over
// col.Fade seconds. A full color (r, g and b all given) is mixed into RGB on
// fixtures that lack amber, white or UV emitters, so "Amber" still shows on
// the RGB-only wash. Fixtures with a color wheel are not touched. It also
// stops the rainbow effect.
func (c *Controller) SetColor(targets []int, col ColorSet) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	idx, err := c.indexes(targets)
	if err != nil {
		return err
	}
	now := c.now()
	c.rainbowSec = 0
	c.stopMotion()
	c.removeFromRuns(idx)
	full := col.R != nil && col.G != nil && col.B != nil
	for _, i := range idx {
		f := &c.cfg.Fixtures[i]
		if !f.HasColor() && col.Dimmer == nil {
			continue
		}
		vals := map[fixture.ChannelType]*int{
			fixture.Red: col.R, fixture.Green: col.G, fixture.Blue: col.B,
			fixture.Amber: col.A, fixture.White: col.W, fixture.UV: col.UV, fixture.Dimmer: col.Dimmer,
		}
		if full {
			r, g, b := float64(*col.R), float64(*col.G), float64(*col.B)
			mix := func(t fixture.ChannelType, v *int, mr, mg, mb float64) {
				if v != nil && *v > 0 && f.Find(t) < 0 {
					k := float64(*v) / 255
					r, g, b = r+mr*k, g+mg*k, b+mb*k
				}
			}
			mix(fixture.Amber, col.A, 255, 150, 0)
			mix(fixture.White, col.W, 255, 255, 255)
			mix(fixture.UV, col.UV, 90, 0, 255)
			ri, gi, bi := int(math.Min(r, 255)), int(math.Min(g, 255)), int(math.Min(b, 255))
			vals[fixture.Red], vals[fixture.Green], vals[fixture.Blue] = &ri, &gi, &bi
		}
		c.beginFade(i, seconds(col.Fade), now)
		for t, v := range vals {
			if v != nil {
				f.Set(t, uint8(clamp(*v, 0, 255)))
			}
		}
	}
	c.changed()
	return nil
}

// FixtureUpdate is the /api/fixture body. Values maps a channel (its 1-based
// position, its type such as "pan", or its name) to a DMX value.
type FixtureUpdate struct {
	Index      int            `json:"index"`
	Brightness *int           `json:"brightness"`
	Enabled    *bool          `json:"enabled"`
	Values     map[string]int `json:"values"`
}

// UpdateFixture changes one fixture's brightness, enabled flag or channels.
func (c *Controller) UpdateFixture(u FixtureUpdate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if u.Index < 0 || u.Index >= len(c.cfg.Fixtures) {
		return fmt.Errorf("no fixture %d", u.Index)
	}
	f := &c.cfg.Fixtures[u.Index]
	delete(c.fades, u.Index)
	if u.Brightness != nil {
		f.Brightness = clamp(*u.Brightness, 0, 100)
	}
	if u.Enabled != nil {
		f.Enabled = *u.Enabled
	}
	for key, v := range u.Values {
		i := channelIndex(*f, key)
		if i < 0 {
			return fmt.Errorf("%s has no channel %q", f.Name, key)
		}
		f.Values[i] = uint8(clamp(v, 0, 255))
	}
	c.changed()
	return nil
}

func channelIndex(f fixture.Fixture, key string) int {
	if n, err := strconv.Atoi(key); err == nil {
		if n >= 1 && n <= len(f.Channels) {
			return n - 1
		}
		return -1
	}
	if i := f.Find(fixture.ChannelType(strings.ToLower(key))); i >= 0 {
		return i
	}
	for i, ch := range f.Channels {
		if strings.EqualFold(ch.Name, key) {
			return i
		}
	}
	return -1
}

// ResetFixture puts a fixture's values back to its channel defaults.
func (c *Controller) ResetFixture(index int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index < 0 || index >= len(c.cfg.Fixtures) {
		return fmt.Errorf("no fixture %d", index)
	}
	f := &c.cfg.Fixtures[index]
	delete(c.fades, index)
	for i, ch := range f.Channels {
		f.Values[i] = ch.Default
	}
	c.changed()
	return nil
}

// ConfigUpdate is the /api/config body. The v0.2 fields (universe,
// fixture_mode, addresses, names) apply to the uplights in patch order.
type ConfigUpdate struct {
	TargetIP    *string  `json:"target_ip"`
	FPS         *int     `json:"fps"`
	Universe    *int     `json:"universe"`
	FixtureMode *int     `json:"fixture_mode"`
	Addresses   []int    `json:"addresses"`
	Names       []string `json:"names"`
}

// UpdateConfig applies a /api/config body.
func (c *Controller) UpdateConfig(u ConfigUpdate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if u.TargetIP != nil {
		ip := strings.TrimSpace(*u.TargetIP)
		if net.ParseIP(ip).To4() == nil {
			return fmt.Errorf("invalid target_ip %q", ip)
		}
		c.cfg.TargetIP = ip
	}
	if u.FPS != nil {
		c.cfg.FPS = clamp(*u.FPS, 1, 44)
	}
	if u.FixtureMode != nil && *u.FixtureMode != 6 {
		return fmt.Errorf("fixture_mode %d is not supported for the uplights; edit the channel map in the patch instead", *u.FixtureMode)
	}
	n := 0
	for i := range c.cfg.Fixtures {
		f := &c.cfg.Fixtures[i]
		if f.Profile != UplightProfile {
			continue
		}
		if u.Universe != nil {
			f.Universe = clamp(*u.Universe, 0, 0x7fff)
		}
		if n < len(u.Addresses) {
			f.Address = clamp(u.Addresses[n], 1, 512)
		}
		if n < len(u.Names) && strings.TrimSpace(u.Names[n]) != "" {
			f.Name = strings.TrimSpace(u.Names[n])
		}
		n++
	}
	c.changed()
	return nil
}

// SetPatch replaces the whole patch. Overlaps are allowed (and reported in
// the state); fixtures that run past channel 512 are rejected.
func (c *Controller) SetPatch(fixtures []fixture.Fixture) error {
	profiles := c.Profiles()
	for i := range fixtures {
		f := &fixtures[i]
		if strings.TrimSpace(f.Name) == "" {
			f.Name = fmt.Sprintf("Fixture %d", i+1)
		}
		if len(f.Channels) == 0 {
			p, ok := fixture.FindIn(profiles, f.Profile)
			if !ok {
				return fmt.Errorf("%s: unknown profile %q and no channels", f.Name, f.Profile)
			}
			m := fixture.FindMode(p, f.Mode)
			f.Mode, f.Channels = m.Name, fixture.CopyChannels(m.Channels)
		}
		for j := range f.Channels {
			if f.Channels[j].Type == "" {
				f.Channels[j].Type = fixture.Generic
			}
		}
		f.Normalize()
		if err := f.Validate(); err != nil {
			return err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg.Fixtures = fixtures
	c.cfg.Locked = nil // the numbers may point at other lights now
	c.fades = map[int]*fade{}
	c.runs = nil
	c.moves = nil
	c.stopMotion()
	c.changed()
	return nil
}

// StartSweep takes over the output with a channel sweep.
func (c *Controller) StartSweep(s Sweep) error {
	if len(s.Steps) == 0 {
		return errors.New("sweep has no steps")
	}
	if s.Universe < 0 || s.Universe > 0x7fff {
		return errors.New("universe out of range")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s.start, s.index = c.now(), 0
	c.sweep = &s
	return nil
}

// StopSweep returns to normal output.
func (c *Controller) StopSweep() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep = nil
}

// StepSweep moves a manual sweep by delta steps (wrapping is not allowed).
func (c *Controller) StepSweep(delta int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sweep == nil {
		return errors.New("no sweep running")
	}
	if !c.sweep.Manual {
		return errors.New("sweep is timed; stop it and start a manual one to step")
	}
	c.sweep.index = clamp(c.sweep.index+delta, 0, len(c.sweep.Steps)-1)
	return nil
}

func (c *Controller) indexes(targets []int) ([]int, error) {
	if targets == nil {
		out := make([]int, len(c.cfg.Fixtures))
		for i := range out {
			out[i] = i
		}
		return out, nil
	}
	for _, i := range targets {
		if i < 0 || i >= len(c.cfg.Fixtures) {
			return nil, fmt.Errorf("no fixture %d", i)
		}
	}
	return targets, nil
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Profiles lists the built-in fixture profiles followed by the custom ones.
func (c *Controller) Profiles() []fixture.Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]fixture.Profile(nil), fixture.Profiles...)
	return append(out, c.cfg.CustomProfiles...)
}

func (c *Controller) findProfile(id string) (fixture.Profile, bool) {
	if p, ok := fixture.FindProfile(id); ok {
		return p, true
	}
	return fixture.FindIn(c.cfg.CustomProfiles, id)
}

// SaveProfile adds or replaces a custom fixture preset and returns it as
// saved. A preset with no ID gets one from its name. Every fixture already
// using the preset is updated to the new channel map, and so are the
// fixtures listed in apply.
func (c *Controller) SaveProfile(p fixture.Profile, apply []int) (fixture.Profile, error) {
	if err := p.Clean(); err != nil {
		return p, err
	}
	p.Custom = true
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, i := range apply {
		if i < 0 || i >= len(c.cfg.Fixtures) {
			return p, fmt.Errorf("no fixture %d", i)
		}
	}
	if _, builtin := fixture.FindProfile(p.ID); builtin {
		return p, fmt.Errorf("%s is built in and can't be changed; save it as a new preset instead", p.ID)
	}
	if p.ID == "" {
		base := "custom-" + fixture.Slug(p.Name)
		if base == "custom-" {
			base = "custom"
		}
		p.ID = base
		for n := 2; ; n++ {
			if _, taken := c.findProfile(p.ID); !taken {
				break
			}
			p.ID = fmt.Sprintf("%s-%d", base, n)
		}
	}
	replaced := false
	for i := range c.cfg.CustomProfiles {
		if c.cfg.CustomProfiles[i].ID == p.ID {
			c.cfg.CustomProfiles[i], replaced = p, true
		}
	}
	if !replaced {
		c.cfg.CustomProfiles = append(c.cfg.CustomProfiles, p)
	}
	targets := map[int]bool{}
	for _, i := range apply {
		targets[i] = true
	}
	for i, f := range c.cfg.Fixtures {
		if f.Profile == p.ID {
			targets[i] = true
		}
	}
	for i := range targets {
		f := &c.cfg.Fixtures[i]
		mode := f.Mode
		if f.Profile != p.ID {
			mode = ""
		}
		m := fixture.FindMode(p, mode)
		f.Profile, f.Mode = p.ID, m.Name
		f.Remap(m.Channels)
		f.Normalize()
		delete(c.fades, i)
	}
	c.changed()
	return p, nil
}

// DeleteProfile removes a custom preset. Fixtures using it keep their
// channel map.
func (c *Controller) DeleteProfile(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, p := range c.cfg.CustomProfiles {
		if p.ID == id {
			c.cfg.CustomProfiles = append(c.cfg.CustomProfiles[:i], c.cfg.CustomProfiles[i+1:]...)
			c.changed()
			return nil
		}
	}
	if _, ok := fixture.FindProfile(id); ok {
		return fmt.Errorf("%s is built in and can't be deleted", id)
	}
	return fmt.Errorf("no preset %q", id)
}
