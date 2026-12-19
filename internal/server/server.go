// Package server is the HTTP API and the embedded web UI.
package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"

	"github.com/dvnley/sonar-dmx-controller/internal/controller"
	"github.com/dvnley/sonar-dmx-controller/internal/fixture"
)

//go:embed web
var webFS embed.FS

// New returns the handler for the API and the UI.
func New(c *controller.Controller, opts Options) http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(static))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The page is built into the app, with no file dates, so Safari would
		// guess how long to keep it and could show an older version's screen
		// after an update. Make it ask every time.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))

	// v0.2 endpoints
	mux.HandleFunc("GET /api/diag", func(w http.ResponseWriter, r *http.Request) { reply(w, c.Diag()) })
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { reply(w, c.State()) })
	mux.HandleFunc("POST /api/test", func(w http.ResponseWriter, r *http.Request) {
		c.StartTest()
		reply(w, c.State())
	})
	mux.HandleFunc("POST /api/blackout", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On *bool `json:"on"`
		}
		if !decode(w, r, &body) {
			return
		}
		c.SetBlackout(body.On)
		reply(w, c.State())
	})
	mux.HandleFunc("POST /api/color", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
			R        *int            `json:"r"`
			G        *int            `json:"g"`
			B        *int            `json:"b"`
			A        *int            `json:"a"`
			W        *int            `json:"w"`
			UV       *int            `json:"uv"`
			Dimmer   *int            `json:"dimmer"`
			Fade     float64         `json:"fade"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.SetColor(targets, controller.ColorSet{R: body.R, G: body.G, B: body.B, A: body.A, W: body.W, UV: body.UV, Dimmer: body.Dimmer, Fade: body.Fade})
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/fixture", func(w http.ResponseWriter, r *http.Request) {
		var body controller.FixtureUpdate
		if decode(w, r, &body) {
			result(w, c, c.UpdateFixture(body))
		}
	})
	mux.HandleFunc("POST /api/master", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Value int `json:"value"`
		}
		if decode(w, r, &body) {
			c.SetMaster(body.Value)
			reply(w, c.State())
		}
	})
	mux.HandleFunc("POST /api/config", func(w http.ResponseWriter, r *http.Request) {
		var body controller.ConfigUpdate
		if decode(w, r, &body) {
			result(w, c, c.UpdateConfig(body))
		}
	})

	// new in this rebuild
	mux.HandleFunc("GET /api/profiles", func(w http.ResponseWriter, r *http.Request) { reply(w, c.Profiles()) })
	mux.HandleFunc("POST /api/profile", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Profile fixture.Profile `json:"profile"`
			Apply   []int           `json:"apply"`
		}
		if !decode(w, r, &body) {
			return
		}
		p, err := c.SaveProfile(body.Profile, body.Apply)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		reply(w, map[string]any{"profile": p, "profiles": c.Profiles(), "state": c.State()})
	})
	mux.HandleFunc("POST /api/profile/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		if !decode(w, r, &body) {
			return
		}
		if err := c.DeleteProfile(body.ID); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		reply(w, map[string]any{"profiles": c.Profiles(), "state": c.State()})
	})
	mux.HandleFunc("POST /api/patch", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures []fixture.Fixture `json:"fixtures"`
		}
		if decode(w, r, &body) {
			result(w, c, c.SetPatch(body.Fixtures))
		}
	})
	mux.HandleFunc("POST /api/fixture/reset", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index int `json:"index"`
		}
		if decode(w, r, &body) {
			result(w, c, c.ResetFixture(body.Index))
		}
	})
	mux.HandleFunc("POST /api/poll", func(w http.ResponseWriter, r *http.Request) {
		c.Poll()
		reply(w, c.Diag())
	})
	mux.HandleFunc("POST /api/sweep", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Universe int                   `json:"universe"`
			Script   string                `json:"script"`
			Manual   bool                  `json:"manual"`
			Plan     *controller.SweepPlan `json:"plan"`
		}
		if !decode(w, r, &body) {
			return
		}
		var steps []controller.Step
		var err error
		switch {
		case body.Plan != nil:
			body.Manual = body.Plan.Manual
			steps, err = body.Plan.Build()
		case body.Script != "":
			steps, err = controller.ParseScript(body.Script)
		default:
			err = errors.New("send a plan or a script")
		}
		if err == nil {
			err = c.StartSweep(controller.Sweep{Universe: body.Universe, Manual: body.Manual, Steps: steps})
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/sweep/stop", func(w http.ResponseWriter, r *http.Request) {
		c.StopSweep()
		reply(w, c.State())
	})
	mux.HandleFunc("POST /api/sweep/step", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Delta int `json:"delta"`
		}
		if decode(w, r, &body) {
			result(w, c, c.StepSweep(body.Delta))
		}
	})
	// live performance
	mux.HandleFunc("POST /api/flash", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On       bool            `json:"on"`
			Fixtures json.RawMessage `json:"fixtures"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			c.SetFlash(body.On, targets)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/strobe", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hz float64 `json:"hz"`
		}
		if decode(w, r, &body) {
			c.SetStrobe(body.Hz)
			reply(w, c.State())
		}
	})
	mux.HandleFunc("POST /api/rainbow", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Seconds float64 `json:"seconds"`
		}
		if decode(w, r, &body) {
			c.SetRainbow(body.Seconds)
			reply(w, c.State())
		}
	})
	mux.HandleFunc("POST /api/scene/{action}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Slot int     `json:"slot"`
			Name string  `json:"name"`
			Fade float64 `json:"fade"`
		}
		if !decode(w, r, &body) {
			return
		}
		var err error
		switch r.PathValue("action") {
		case "save":
			err = c.SaveScene(body.Slot, body.Name)
		case "recall":
			err = c.RecallScene(body.Slot, body.Fade)
		case "clear":
			err = c.ClearScene(body.Slot)
		default:
			fail(w, http.StatusNotFound, "unknown scene action")
			return
		}
		result(w, c, err)
	})
	mux.HandleFunc("GET /api/programs", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"programs": controller.Programs, "palettes": controller.Palettes})
	})
	mux.HandleFunc("POST /api/program", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
			controller.ProgramRun
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.StartProgram(targets, body.ProgramRun)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/program/stop", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.StopProgram(targets)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/hit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On       bool            `json:"on"`
			Color    string          `json:"color"`
			Lock     bool            `json:"lock"`
			Fixtures json.RawMessage `json:"fixtures"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.SetHit(body.On, body.Color, targets, body.Lock)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/show/aim", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
			X        float64         `json:"x"`
			Y        float64         `json:"y"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.SetAim(targets, body.X, body.Y)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/aim/save", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name   string `json:"name"`
			Remove bool   `json:"remove"`
		}
		if decode(w, r, &body) {
			result(w, c, c.SaveAim(body.Name, body.Remove))
		}
	})
	mux.HandleFunc("POST /api/undo", func(w http.ResponseWriter, r *http.Request) {
		result(w, c, c.Undo())
	})
	mux.HandleFunc("POST /api/check", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stop bool `json:"stop"`
		}
		if decode(w, r, &body) {
			c.StartCheck(body.Stop)
			result(w, c, nil)
		}
	})
	mux.HandleFunc("POST /api/auto", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On          *bool `json:"on"`
			Sensitivity *int  `json:"sensitivity"`
		}
		if decode(w, r, &body) {
			c.SetAuto(body.On, body.Sensitivity)
			result(w, c, nil)
		}
	})
	mux.HandleFunc("POST /api/club", func(w http.ResponseWriter, r *http.Request) {
		var body controller.ClubSettings
		if decode(w, r, &body) {
			result(w, c, c.SetClub(body))
		}
	})
	mux.HandleFunc("POST /api/auto/level", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Level float64 `json:"level"`
		}
		if decode(w, r, &body) {
			c.AutoLevel(body.Level)
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("POST /api/mic/bands", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Bass float64 `json:"bass"`
			Mid  float64 `json:"mid"`
			High float64 `json:"high"`
		}
		if decode(w, r, &body) {
			c.MicBands(body.Bass, body.Mid, body.High)
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("POST /api/beat", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Source string  `json:"source"`
			BPM    float64 `json:"bpm"`
		}
		if decode(w, r, &body) {
			c.BeatBPM(body.Source, body.BPM)
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("POST /api/group", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures   json.RawMessage `json:"fixtures"`
			Brightness *int            `json:"brightness"`
			Enabled    *bool           `json:"enabled"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.SetGroup(targets, body.Brightness, body.Enabled)
		}
		result(w, c, err)
	})
	// show mode
	mux.HandleFunc("POST /api/movement", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
			controller.MoveRun
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.StartMovement(targets, body.MoveRun)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/movement/stop", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.StopMovement(targets)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/show/speed", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Speed float64 `json:"speed"`
			Music bool    `json:"music"`
		}
		if decode(w, r, &body) {
			c.SetShowSpeed(body.Speed, body.Music)
			result(w, c, nil)
		}
	})
	mux.HandleFunc("POST /api/show/group", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
			On       *bool           `json:"on"`
			Level    *int            `json:"level"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.ShowGroup(targets, body.On, body.Level)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/show/lock", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fixtures json.RawMessage `json:"fixtures"`
			On       bool            `json:"on"`
		}
		if !decode(w, r, &body) {
			return
		}
		targets, err := parseTargets(body.Fixtures)
		if err == nil {
			err = c.SetLock(targets, body.On)
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/faders", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Universe int            `json:"universe"`
			Values   map[string]int `json:"values"`  // channel -> value
			Release  []int          `json:"release"` // channels to hand back
			All      bool           `json:"release_all"`
		}
		if !decode(w, r, &body) {
			return
		}
		vals := map[int]int{}
		for k, v := range body.Values {
			n, err := strconv.Atoi(k)
			if err != nil {
				fail(w, http.StatusBadRequest, "channel "+k+" is not a number")
				return
			}
			vals[n] = v
		}
		if body.All || len(body.Release) > 0 {
			c.ReleaseFaders(body.Universe, body.Release)
		}
		result(w, c, c.SetFaders(body.Universe, vals))
	})
	mux.HandleFunc("POST /api/show/setup", func(w http.ResponseWriter, r *http.Request) {
		result(w, c, c.SetupRig())
	})
	mux.HandleFunc("POST /api/position", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index int     `json:"index"`
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
		}
		if decode(w, r, &body) {
			result(w, c, c.SetPosition(body.Index, body.X, body.Y))
		}
	})
	// moods and the schedule
	mux.HandleFunc("POST /api/mood/{action}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID     string             `json:"id"`
			Name   string             `json:"name"`
			Fade   float64            `json:"fade"`
			Delta  int                `json:"delta"`
			Index  int                `json:"index"`
			Motion *controller.Motion `json:"motion"`
		}
		if !decode(w, r, &body) {
			return
		}
		var err error
		switch r.PathValue("action") {
		case "save":
			_, err = c.SaveMood(body.ID, body.Name)
		case "play":
			err = c.PlayMood(body.ID, body.Fade)
		case "rename":
			err = c.RenameMood(body.ID, body.Name)
		case "delete":
			err = c.DeleteMood(body.ID)
		case "move":
			err = c.MoveMood(body.ID, body.Delta)
		case "point-mark":
			_, err = c.MarkPoint(body.ID)
		case "point-delete":
			err = c.EditPoint(body.ID, body.Index, true, 0)
		case "point-move":
			err = c.EditPoint(body.ID, body.Index, false, body.Delta)
		case "point-show":
			err = c.ShowPoint(body.ID, body.Index)
		case "motion":
			if body.Motion == nil {
				err = errors.New("send motion")
			} else {
				err = c.SetMotion(body.ID, *body.Motion)
			}
		case "starters":
			c.AddStarterMoods()
		default:
			fail(w, http.StatusNotFound, "unknown mood action")
			return
		}
		result(w, c, err)
	})
	mux.HandleFunc("POST /api/schedule", func(w http.ResponseWriter, r *http.Request) {
		var body controller.Schedule
		if decode(w, r, &body) {
			result(w, c, c.SetSchedule(body))
		}
	})
	mux.HandleFunc("GET /api/remote", func(w http.ResponseWriter, r *http.Request) {
		urls := opts.URLs
		if opts.LiveURLs != nil {
			urls = opts.LiveURLs()
		}
		info := map[string]any{"enabled": opts.PIN != "", "urls": urls}
		if urls == nil {
			info["urls"] = []string{}
		}
		if isLocal(r) {
			info["pin"] = opts.PIN
		}
		reply(w, info)
	})
	// QR code for one of the remote addresses, with the PIN built in. Only
	// this Mac may draw it, since it holds the PIN.
	mux.HandleFunc("GET /api/remote/qr", func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) || opts.PIN == "" {
			fail(w, http.StatusForbidden, "the QR code is only shown on the Mac")
			return
		}
		urls := opts.URLs
		if opts.LiveURLs != nil {
			urls = opts.LiveURLs()
		}
		want := r.URL.Query().Get("url")
		ok := false
		for _, u := range urls {
			ok = ok || u == want
		}
		if !ok {
			fail(w, http.StatusNotFound, "that address is not one of this Mac's")
			return
		}
		svg, err := qrSVG(remoteLink(want, opts.PIN))
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(svg))
	})
	return guard(opts, mux)
}

// parseTargets accepts "all", a missing field, a list of indexes, or one index.
func parseTargets(raw json.RawMessage) ([]int, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "all" {
			return nil, nil
		}
		return nil, errors.New(`fixtures must be "all" or a list of indexes`)
	}
	var list []int
	if json.Unmarshal(raw, &list) == nil {
		return list, nil
	}
	var one int
	if json.Unmarshal(raw, &one) == nil {
		return []int{one}, nil
	}
	return nil, errors.New(`fixtures must be "all" or a list of indexes`)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return false
	}
	return true
}

func result(w http.ResponseWriter, c *controller.Controller, err error) {
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, c.State())
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
