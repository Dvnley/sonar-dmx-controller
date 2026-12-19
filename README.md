# Sonar DMX Controller

A small Mac app that drives the lighting rig over Art-Net. It runs a web UI at
<http://127.0.0.1:8080> and sends ArtDmx to a DMX-AN2 node (default `2.0.0.1`,
universe 0) at 40 frames per second, finding the node with ArtPoll.

v0.3 is a rebuild of v0.2 (whose source was lost). It keeps the v0.2 API and
adds fixture profiles, an editable patch and a channel sweep page.

## Signal chain

MacBook → USB-C Ethernet → DMX-AN2 (Art-Net node) → Port A DMX OUT → wireless
DMX transmitter → receivers on the fixtures.

- Mac USB Ethernet: IPv4 **manual**, `2.0.0.2`, subnet `255.0.0.0`, no router.
- DMX-AN2: `2.0.0.1`, Port A set to Output, Art-Net, universe 0.
- Only run one Art-Net sender at a time (this app, *or* a probe script, *or*
  another lighting app). Two senders make the lights flicker.

## Running it

1. Download `Sonar_DMX_Controller_v0.3` (from the CI build artifact, or build it
   yourself, see below).
2. Double-click `START-APPLE-SILICON.command` (M1 and newer) or
   `START-INTEL.command`. The browser opens on the controller.
3. If macOS says it "could not verify" the script, click **Done** (not Move
   to Trash). Then either open System Settings, Privacy & Security, and
   click **Open Anyway** at the bottom (once for the script, once for the
   binary), or unblock the whole folder in Terminal:
   `xattr -dr com.apple.quarantine <drag the folder here>`.
   This happens because the app is not signed with an Apple developer ID.

The status pill at the top says whether the Mac has a `2.x.x.x` address and
whether the AN2 answered ArtPoll. The Setup tab has the details.

Settings, the patch and the last values are saved to
`~/Library/Application Support/SonarDMX/config.json`. Delete that file to go
back to the default rig.

Command-line flags: `-addr 127.0.0.1:8080`, `-config <path>`, `-no-browser`,
`-remote`, `-pin <digits>`.

## Phone or iPad remote

The Mac still sends the Art-Net; the phone or iPad is a touch remote for it.

1. Start the app as usual (any START file: they all let phones join). The
   Mac and the phone must be on the same Wi-Fi, or the Mac can join the
   phone's Personal Hotspot.
2. On the Mac, tap **Use your phone** on the Show tab. It shows a **QR code**.
3. Point the phone's Camera at the QR code and tap the link that pops up.
   The PIN is in the code, so it signs in by itself. Then tap Share,
   **Add to Home Screen** to get an app icon.

No camera? Under the QR code, "Type it in instead" shows the address (such
as `http://Danleys-MacBook.local:8080`) and the 6-digit PIN.

The PIN is made once and saved in the config, so the iPad stays signed in.
Other devices without it see only the PIN page. The Mac itself never needs
the PIN. If the iPad can't connect, check that macOS allowed incoming
connections for the app (System Settings, Network, Firewall).

## iPad app (no Mac needed)

There is also a standalone iPad app that sends the Art-Net from the iPad
itself, over a USB-C Ethernet adapter or Wi-Fi. See [ios/README.md](ios/README.md)
for installing it with Xcode and connecting the AN2.

## The rig (default patch)

| Fixture | Profile | Mode | Universe | Address |
| --- | --- | --- | --- | --- |
| Spots | Gobo moving-head spot | 11CH | 0 | 1 |
| Chauvet wash | Chauvet wash | 3CH (R G B) | 0 | 17 |
| Spider | Spider moving wash | 10CH | 0 | 34 |
| Uplight 1-6 (off) | Chauvet Freedom Flex H4 IP | 6CH (R G B A W UV) | 0 | 1, 7, 13, 19, 25, 31 |

Lights of one type share an address, so one patch line drives them all. The
uplights stay in the patch but are switched off, because 1-36 overlaps the
others. An older config keeps its own patch: the Show tab offers **Load my
rig** to switch to this one.

Spot channels, 10CH (checked on the rig: 1, 3, 6, 9 and 10; the rest is the
usual layout for these spots):

1 Up/down · 2 Up/down fine · 3 Left/right · 4 Left/right fine · 5 Move speed ·
6 Brightness · 7 Strobe · 8 not checked · 9 Color wheel · 10 Pattern spin/spread

Configs saved with the first 11CH guess are moved to this layout on launch.

Spider channels, 10CH (checked on the rig, except 1 and 10):

1 not known · 2 Red · 3 Green · 4 Blue · 5 White · 6 Amber · 7 UV ·
8 Strobe · 9 Party mode · 10 not known

Configs saved with the first spider guess are moved to this layout on launch.

If a light does the wrong thing, check it in **Channel sweep** and fix its
channel map in the Patch tab or make a preset in **Fixture presets**. The old
9CH spot profile is still there.

## Auto mode

The big **Auto** button on the Show tab lets the music run the lights. In the
browser on the Mac it listens with the Mac's mic: quiet music gets slow, calm
looks and loud music gets fast, busy ones. It changes look every phrase (32
beats, or about 25 seconds), jumps straight to a big look when the music
drops, and gives the room to the spots (a spotlight moment) when a loud part
suddenly goes quiet. **Mic sensitivity** sets how loud counts as loud. With no
mic (on a phone or iPad) Auto still changes looks by itself at the Speed
slider's pace. Blackout still works while Auto is on; picking a look by hand,
or the schedule playing one, turns Auto off. The mic has to stay on, so keep
the browser page on the Mac open.

While it listens, a live picture shows what the mic hears: the bars are the
sound from bass to treble, the white line is the loudness, the dot flashes on
each hit and the big circle pulses on each beat, with the BPM underneath. If
it says it can't hear anything, turn the music up, move the Mac nearer or
raise the sensitivity. The beat finder only sends steady beats, so a noisy
room doesn't make the lights stutter.

On the Show tab the **Looks** row plays any saved look with one tap
(**+ New looks** adds ready-made ones you don't have yet, such as *Under
water*). Keys on the Mac: **A** Auto, **B** Blackout, **F** Flash (hold),
**S** Strobe, **1-9** the first nine looks.

**Holiday looks** have their own **Holidays** row under the looks, with the
next holiday first: *Christmas lights*, *Candy cane*, *Silent night*,
*Festival of lights* (Hanukkah), *New Year's Eve*, *Valentine's*,
*St Patrick's*, *Fourth of July*, *Halloween*, *Haunted house* and
*Thanksgiving*. Each gives the wash, the spider and the spots their own job
(for example on Halloween the spider adds its UV). They come with five new
effects you can also use on their own: **Twinkle** (fairy lights), **Color
march** (colors stepping along, like a red/green chase), **Fireworks**,
**Candlelight** (uses the spider's amber) and **Spooky** (a dying-bulb
flicker), plus holiday choices under **Effect colors** (Christmas, Candy
cane, Winter, Hanukkah, Gold & silver, Valentine, Shamrock, Stars & stripes,
Halloween, Harvest). An existing setup gets the holiday looks once after the
update; your own looks are not touched, and a holiday look you delete stays
deleted. The spots stay on the open (white) slot of their color wheel in
these looks, because the wheel's colors aren't mapped yet.

**More tools on the Show tab:**
- **Hold for color**: hold White, Red, Blue, Green, UV or Amber and every light goes that color until you let go (keys: hold W, R, U).
- **Strobe speed**: Slow, Medium or Fast for the Strobe button.
- **Looks bar**: pick how looks come in (Snap, Fade, Slow fade), **Back** returns to what was on before the last look (key Z, press again to go forward), and **+ Save what's on** saves the current lights as a look.
- **Aim the spots**: in the Spots panel, drag on the square to point them, tap Middle, or save places like "Dance floor" and tap them later. Movements keep running around the aim.
- **Hold for color**: 11 colors (White, Red, Orange, Amber, Yellow, Green, Cyan, Blue, Purple, Pink, UV), each with its own key shown on the button. Hold for as long as you want the color. Hold 2 seconds (button or key) and it locks on, or turn on **Lock** next to the colors so a tap keeps the color on. Tap a locked color again to let it go. A locked color stays on under new looks and Auto; Blackout clears it.
- **Lock lights**: tap a light (say Spots) and press **Lock**, or use the Lock lights row on Everything. A locked light stays exactly as it is: looks, Auto, the schedule, the beat show, effects, flash, strobe and the Master slider all leave it alone, while you can still aim it and change it from its own box. Blackout and Lights off still turn it off. Locks are saved and survive a restart.
- **Check my lights**: walks each light through red, green, blue and white, and the spots through middle, left, right and both tilts, one light at a time, so you can see before a gig that everything answers.
- **Auto in the schedule**: a schedule line can be "Auto (follows the music)", and Auto stays on after the app restarts until you turn it off.

The **Water** effect ripples blue and white through the lights, with the
white crests on the spider's own white channel.

## Beat show (club routines, Pump, build-ups and drops)

The **Beat show** box on the Show tab runs the whole rig on the beat like a club
light show. Pick a routine and the spots, the Chauvet wash and the spider each
get their own part:

- **Pump**: everything pumps with the kick drum, like moving the master up and
  down on the beat. The wash hits on the kick, the spider breathes the other
  way, the spots nod down on the beat.
- **Color hits / Color pump / Color swell / Color snap**: the whole rig in one
  color at a time, with no white flashes or strobe. Hits: a new color every
  beat that hits and dies away. Pump: one color a bar, pumping deep on every
  kick. Swell: the color swells through the bar and cuts to the next on the 1.
  Snap: solid color at full, a new one every beat. Their build-ups change
  color faster instead of going white, and the drop slams in a new color.
  The **No white flashes or strobe** switch does the same for any routine.
- **Four on the floor**: wash on 1 and 3, spider on 2 and 4, spots jump to a
  new corner every beat.
- **Ping pong**: the color bounces between wash and spider, the spots swing
  across to meet it.
- **Rave**: fast color jumps, spider strobes on the off-beat, spots spin a
  circle every bar, a drum roll every 4 bars.
- **Call & answer**: wash, then spider, then spots each get a bar, then
  everyone together.
- **Slow groove**: smooth color fades each bar with a soft bump.

The show counts bars (4 beats) and phrases (8 bars), shown by the dots and
bars at the top. Every few phrases it **builds up** by itself (hits double
from quarter notes to eighths to sixteenths, the lights get brighter and
whiter, the spots rise and spin faster, a split second of dark) and then
**drops** (a white hit, a strobe burst and the busiest version of the routine
for 8 bars). Buttons do the same by hand: **Build up** (2, 4 or 8 bars, then
drops), **DROP** (key D), **Break** (calm part), **Tap on the 1** (lines up
the bars). **Pump** adds extra pump to any routine; **Feel** runs it at half
or double time. With the Mac's mic open, a big jump in the music drops and a
quiet part goes to a break.

Tempo comes from Serato (Link), the Mac's mic or TAP. With none, the Speed
slider sets it (60-180 BPM, 120 in the middle).

**TAP to sync a look.** Pick any look, then tap TAP (next to Strobe) along
with the music. The first tap is the 1. From the second tap the look follows
your tempo: its effects and movement switch to following the beat, and a
still look gets a soft pulse. A tapped tempo keeps going after you stop
tapping; tap again (after a 2-second pause) to start over on a new 1.

## Serato tempo (Ableton Link)

The app listens for Ableton Link, which Serato DJ Pro can share: click the LINK
button in the top-left corner of the main Serato window so it lights up
(Serato also asks for Simple or Smart Sync and Snap to Beatgrid in Setup >
DJ Preferences). Serato must be on the same Mac or the same network.
When a Link session shows up:

- a green "Serato linked · 124 BPM" pill appears on the Show tab,
- effects and spot moves switch to following the beat, so they speed up and
  slow down with the DJ's tempo on their own (and Auto keeps time with it),
- a note pops up when the tempo moves by 2 BPM or more, and the Safari tab
  title shows the new BPM if the tab is in the background.

Serato's tempo wins over the mic and Tap while it is linked. The app only
listens; it never changes Serato's tempo. The first time, macOS may ask
whether to allow incoming network connections: allow it. On macOS 15 or
later, also turn on Serato DJ Pro and Terminal in System Settings > Privacy &
Security > Local Network.

## Waveform colors

The "Waveform colors" effect (and the ready-made look of the same name)
colors the lights the way Serato colors its waveform: red for bass, green for
mids, blue for highs. It listens with the Mac's mic, so keep the Show tab open
in Safari on the Mac; tap anywhere on the page (or the Listen button) the first
time so Safari opens the mic. With nothing heard it drifts slowly in purple.
The Size slider spreads it, so some lights lean to the bass and others to the
highs.

## Pages

- **Show** (the default; the other tabs are behind **More**): pick a light at the top (or Everything) and the panel below shows only what that light can do. At the top:
  BLACKOUT, FLASH (hold), strobe, a level for all lights, and one **Speed**
  slider (Slow to Fast, or Follow the beat with TAP) that changes everything
  that is running. Then party programs for every color light and movement
  patterns (Circle, Side to side, Up and down, Figure 8, Wander) for every
  moving light. Below, one box per light type (Spots, Chauvet wash, Spider)
  with its DMX address, on/off, brightness, colors, its own effect and
  movement, aim sliders named for what they do, and every channel with its
  number. The last button, **Schedule**, saves the current look by name and
  plays looks (or Lights off) at set times, every day or on chosen days.
- **Faders**: every DMX channel 1-512 by hand, 16 at a time like a hardware desk, labelled with the light and what the channel does. A moved fader overrides the app on that channel until you tap Auto or hand everything back. Blackout still wins. Also says plainly whether the Mac can reach the AN2.
- **Perform** (built for the iPad). Pick a layout at the top:
  - **Groups**: a column per fixture type (uplights, wash, spot) with color
    pads, a level fader, a FLASH button for just that group and a Programs
    button. The spot column has a pan/tilt pad and a dimmer instead.
  - **Desk**: vertical faders like a lighting console. One level fader and
    Flash per group, R/G/B/A/W/UV faders for the group picked with **Sel**,
    program speed, and master with blackout.
  - **Stage**: a map of the room. Tap lights (or All / a group) to select
    them, then tap a color, set the level or start a program for just those.
    Tick **Move lights** and drag them to where they really are; positions
    are saved with the patch. Running programs show live on the map.
  - **Pads**: the original big color pads, color wheel, strobe and rainbow.

  Under every layout: **FLASH** (hold for full white), **BLACKOUT** and
  master, then **Programs**: Chase, Color jump, Color fade, Rainbow, Wave,
  Pulse, Strobe pop, Police, Fire and Sparkle. Tap one to start it on the
  lights shown next to the title. **Speed** runs from 30 to 240 BPM,
  **Size** goes from all lights together to spread across them, and
  **Variation** picks the colors (Rainbow, Warm, Cool, Party, Red/Blue,
  Pink/Purple). Tapping a color on a light takes it out of its program.

  **Music mode** makes programs step on the beat; Speed then picks ¼ to 4
  steps per beat. Tap **TAP** along with the music (4 taps sets the tempo),
  or press **Listen with this Mac's mic** in the browser on the Mac to
  follow the kick drum. The mic only works on the Mac (browsers block it on
  the iPad over Wi-Fi), so on the iPad use TAP.

  The fade chips set how long color changes and scene recalls take. Scenes:
  tap **Save to…** then a slot to store the current look, tap a saved scene
  to fade to it (this stops programs). On the RGB-only wash, the Amber,
  White, UV and Warm pads are mixed from red, green and blue.
- **Fixtures**: master, blackout, RGBW test, color presets and mixer for all (or
  ticked) color fixtures, and a card per fixture with brightness and a fader
  per channel. Moving heads get a pan/tilt pad plus Center, Light on/off and
  Reset buttons.
- **Patch**: name, profile, mode, universe and address per fixture, an
  editable channel map (name, type, default value), a **Free** button that
  moves a fixture to the first free address, overlap warnings and a DMX map.
  Nothing changes until you press **Save patch**.
- **Fixture presets**: make your own sliders for a fixture model. Open a
  built-in profile (or **Start from this fixture**, or **New preset**), then
  set each DMX channel's slider name, type (pan, tilt, dimmer, color wheel,
  gobo, prism, focus, shutter, speed, auto, reset, generic and so on), the
  value it starts at, and optional buttons such as
  `White=0, Red=14, Blue=28` that appear under the slider on the Fixtures
  tab. Tick the fixtures that should use it and press **Save preset**.
  Presets are saved in the config, show up in the Patch tab's profile list,
  and editing one updates every fixture that uses it. Built-in profiles
  can't be changed, only copied.
- **Channel sweep**: the old `artnet.py` probe, built in. It takes over the
  output while it runs (everything not listed is 0), so you never need to stop
  the app to probe. Use **Manual** to step with Next/Prev and type what each
  channel did; notes are kept in the browser so you can copy them out.
  Presets: spot pass 1 (channels 1-9 alone), spot pass 2 (pan/tilt centered,
  dimmer and shutter open) and the wash R, G, B check. You can also paste a
  probe script such as `5:17=255;5:18=255;5:19=255;5:17=255,18=255,19=255;2:`.
- **Setup**: node IP, frame rate, diagnostics, and the nodes that answered
  ArtPoll.

## API

Tools: `POST /api/hit {on, color}`, `/api/show/aim {fixtures, x, y}`, `/api/aim/save {name, remove}`, `/api/undo`, `/api/check {stop}`.

Auto: `POST /api/auto {on, sensitivity}`, `POST /api/auto/level {level}` (mic RMS 0-1, a few times a second).

All POST bodies are JSON. Every POST returns the full state (like
`GET /api/state`) or `{"error": "..."}` with status 400.

Show mode endpoints:

| Endpoint | Body | Notes |
| --- | --- | --- |
| `POST /api/movement` | `{"fixtures", "pattern", "speed", "size", "music"}` | patterns: circle, sweep, nod, figure8, wander; moves around the aim |
| `POST /api/movement/stop` | `{"fixtures"}` | back to the aim |
| `POST /api/show/speed` | `{"speed", "music"}` | 0-100, applied to every program and movement without restarting them |
| `POST /api/show/group` | `{"fixtures", "on", "level"}` | turning on opens a closed brightness channel |
| `POST /api/show/setup` | `{}` | loads the default patch above |

v0.2 endpoints:

| Endpoint | Body | Notes |
| --- | --- | --- |
| `GET /api/diag` | | `{an2_online, artnet_ip_ok, local_ips, target, ...}` |
| `GET /api/state` | | Everything, including the patch and overlaps |
| `POST /api/test` | `{}` | Red, green, blue, white, one second each |
| `POST /api/blackout` | `{}` or `{"on": true}` | `{}` toggles |
| `POST /api/color` | `{"fixtures": "all" \| [i], "r", "g", "b", "a", "w", "uv"}` | 0-255, missing colors are left alone; `"dimmer"` also accepted |
| `POST /api/fixture` | `{"index", "brightness"}` or `{"index", "enabled"}` | brightness 0-100 |
| `POST /api/master` | `{"value"}` | 0-100 |
| `POST /api/config` | `{"target_ip", "fps", "universe", "addresses", "names"}` | `universe`, `addresses`, `names` apply to the uplights in order |

Fixture indexes are 0-based positions in the patch.

New in v0.3:

| Endpoint | Body |
| --- | --- |
| `POST /api/fixture` | `{"index", "values": {"pan": 128, "6": 255, "Gobo": 40}}`: a channel by type, 1-based number or name |
| `POST /api/fixture/reset` | `{"index"}`: back to channel defaults |
| `GET /api/profiles` | Built-in fixture profiles, then your custom presets (`"custom": true`) |
| `POST /api/profile` | `{"profile": {"id", "name", "notes", "modes": [{"name", "channels": [{"name", "type", "default", "stops": [{"name", "value"}]}]}]}, "apply": [i]}`: save a custom preset (no `id` = new) and switch fixtures `i` to it |
| `POST /api/profile/delete` | `{"id"}`: delete a custom preset; fixtures keep their channels |
| `POST /api/patch` | `{"fixtures": [...]}`: replace the patch |
| `POST /api/sweep` | `{"universe", "plan": {"from", "to", "value", "hold", "gap", "base", "manual"}}` or `{"universe", "script", "manual"}` |
| `POST /api/sweep/step` | `{"delta": 1}` or `-1` for a manual sweep |
| `POST /api/sweep/stop` | `{}` |
| `POST /api/poll` | `{}`: send ArtPoll now |
| `POST /api/color` | also takes `"fade"` in seconds |
| `POST /api/flash` | `{"on": true}` while held, `{"on": false}` on release |
| `POST /api/strobe` | `{"hz": 5}`, 0 stops |
| `POST /api/rainbow` | `{"seconds": 10}` per cycle, 0 stops |
| `POST /api/scene/save`, `/recall`, `/clear` | `{"slot": 0-7, "name", "fade"}` |
| `POST /api/flash` | also takes `"fixtures": [i]` to flash only those |
| `GET /api/programs` | The program and variation catalog |
| `POST /api/program` | `{"fixtures": "all" \| [i], "program": "chase", "speed": 0-100, "size": 0-100, "variation": 0-5, "music": false}` |
| `POST /api/program/stop` | `{"fixtures": [i]}`, or `{}` to stop everything |
| `POST /api/beat` | `{"source": "tap" \| "mic"}`: one beat, returns 204 |
| `POST /api/club` | `{"on", "mode", "colors", "auto_build", "build_bars", "feel", "pump", "action": "build" \| "drop" \| "break" \| "one"}`: the beat show; returns state (`club`) |
| `POST /api/group` | `{"fixtures": [i], "brightness": 0-100, "enabled": true}`, either field optional |
| `POST /api/position` | `{"index", "x", "y"}`: stage map position, 0-1 |

Example: `curl -s -X POST localhost:8080/api/color -d '{"fixtures":"all","r":255}'`

## Building

Needs Go 1.23 or newer.

```sh
make test                 # vet + unit tests
go run . -no-browser      # run from source
./scripts/build-mac.sh    # both Mac binaries + START scripts in dist/
```

`build-mac.sh` cross-compiles from any OS, so it also runs in CI. Every push
uploads a ready-to-run `Sonar_DMX_Controller_v0.3` folder as a build artifact.

## Code layout

- `main.go`: flags, starts the web server and the output loop
- `internal/artnet`: ArtDmx and ArtPoll packets, the UDP socket
- `internal/fixture`: profiles, patch, overlap check, frame rendering
- `internal/controller`: show state, RGBW test, channel sweep, config file
- `internal/server`: HTTP API and the embedded web UI (`web/`)
