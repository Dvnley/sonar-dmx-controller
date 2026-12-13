"use strict";
// Beat show: club routines on the beat, with build-ups and drops. The
// controller does the lights; this draws the beat and bar counter and sends
// the buttons.

const CLUB_SAYS = {
  hits: "The whole rig shows one color and gets a new one on every beat, hitting at full and dying away. No flashing.",
  colorpump: "Like the build-up, but steady: a new color slams in on every beat and dies away. No flashing.",
  swell: "One color swells up through the bar, then cuts to the next color on the 1. No flashing.",
  snap: "Solid color at full brightness, snapping to a new color on every beat. No flashing.",
  pump: "The wash pumps on every kick, the spider breathes the other way, and the spots nod down on the beat.",
  four: "Wash hits on 1 and 3, spider on 2 and 4, and the spots jump to a new corner every beat.",
  pingpong: "The color bounces between the wash and the spider on every beat, and the spots swing across to meet it.",
  rave: "Fast color jumps on the wash, the spider strobes white on the off-beat, the spots spin a circle every bar, with a drum roll every 4 bars.",
  callanswer: "Bar 1 the wash, bar 2 the spider answers, bar 3 the spots, bar 4 everyone together on double-time hits.",
  groove: "Smooth color fades that change every bar, a soft bump on 1 and 3, and the spots drifting in a slow figure 8.",
};
const CLUB_COLORS = [[-1, "Mix", "A new color set every phrase"], [3, "Party"], [0, "Rainbow"], [1, "Warm"], [2, "Cool"], [4, "Red/Blue"], [5, "Pink/Purple"]];

let clubSig = "", clubPumpTouched = 0;
const clubClock = { phase: 0, at: 0, bpm: 120, on: false, section: "", buildFrom: 0, progress: 0 };

function clubSend(body) { return api("/api/club", body); }

$("#cl-cpump").onclick = () => {
  const c = state && state.club;
  if (c && c.on && c.mode === "colorpump") return clubSend({ on: false });
  return clubSend({ on: true, mode: "colorpump", no_flash: true, auto_build: false });
};
$("#cl-on").onclick = () => clubSend(state.club && state.club.on ? { on: false } : { on: true });
$("#cl-build").onclick = () => clubSend({ on: true, action: "build" });
$("#cl-drop").onclick = () => clubSend({ on: true, action: "drop" });
$("#cl-break").onclick = () => clubSend({ on: true, action: "break" });
$("#cl-one").onpointerdown = e => { e.preventDefault(); clubSend({ action: "one" }); };
$("#cl-tap").onpointerdown = e => { e.preventDefault(); fetch("/api/beat", { method: "POST", body: '{"source":"tap"}' }); $("#cl-tap").classList.add("on"); setTimeout(() => $("#cl-tap").classList.remove("on"), 120); };
$("#cl-more").open = loadPref("clmore", false);
$("#cl-more").ontoggle = () => savePref("clmore", $("#cl-more").open);
$("#cl-nf").onchange = e => clubSend({ no_flash: e.target.checked });
$("#cl-autob").onchange = e => clubSend({ auto_build: e.target.checked });
$("#cl-pump").oninput = e => {
  clubPumpTouched = Date.now();
  $("#cl-pumpv").textContent = pumpWord(+e.target.value);
  throttled("clubpump", () => clubSend({ pump: +e.target.value }));
};
$$("#cl-bars-len button").forEach(b => b.onclick = () => clubSend({ build_bars: +b.dataset.v }));
$$("#cl-feel button").forEach(b => b.onclick = () => clubSend({ feel: +b.dataset.v }));
function pumpWord(v) { return v === 0 ? "Off" : v < 35 ? "A little" : v < 70 ? "Medium" : "Hard"; }

function clubSource(c) {
  const b = state.perform.beat || {};
  if (!c.locked) return "own tempo · Speed slider sets it";
  if (b.link) return "Serato";
  return b.source === "tap" ? "tapped" : "from the mic";
}

function renderClub() {
  const c = state && state.club;
  if (!c) return;
  const el = $("#cl");
  el.classList.toggle("on", c.on);
  const cp = c.on && c.mode === "colorpump";
  $("#cl-cpump").classList.toggle("on", cp);
  $("#cl-cpump b").textContent = cp ? `COLOR PUMP · ${Math.round(c.bpm)} BPM` : "COLOR PUMP";
  $("#cl-cpumpsub").textContent = cp ? "Pumping. Hit TAP along with the music to set the speed · tap here to stop"
    : "One tap: solid colors pumping on the beat, no flashing · key P";
  const btn = $("#cl-on");
  btn.classList.toggle("on", c.on);
  btn.querySelector("b").textContent = c.on ? "■ Stop beat show" : "Beat show";
  $("#cl-onsub").textContent = c.on ? "Tap to stop" : "Club routines on the beat, with build-ups and drops";
  Object.assign(clubClock, { phase: c.phase, at: performance.now(), bpm: c.bpm || 120, on: c.on, section: c.section, buildFrom: c.build_from || 0, progress: c.progress });

  const words = { groove: "Groove", build: `Building up · ${Math.round(c.progress * 100)}%`, drop: "DROP!", break: "Break" };
  const sec = $("#cl-section");
  sec.textContent = c.on ? words[c.section] || "" : "Off";
  sec.className = "cl-sec-" + (c.on ? c.section : "off");
  $("#cl-bpmn").textContent = Math.round(c.bpm);
  $("#cl-src").textContent = c.on ? clubSource(c) : "";

  if (Date.now() - clubPumpTouched > 3000) { $("#cl-pump").value = c.pump; $("#cl-pumpv").textContent = pumpWord(c.pump); }
  $("#cl-autob").checked = c.auto_build;
  const oneCol = ["hits", "colorpump", "swell", "snap"].includes(c.mode);
  $("#cl-nf").checked = c.no_flash;
  $("#cl-nf").disabled = c.on && oneCol;
  $("#cl-nfwrap").classList.toggle("hidden", !c.on);
  $("#cl-nfwrap").title = oneCol ? "One-color routines never flash" : "";
  $$("#cl-bars-len button").forEach(b => b.classList.toggle("on", +b.dataset.v === c.build_bars));
  $$("#cl-feel button").forEach(b => b.classList.toggle("on", +b.dataset.v === c.feel));
  $("#cl-break").classList.toggle("on", c.on && c.section === "break");
  $("#cl-build").classList.toggle("on", c.on && c.section === "build");

  const sig = JSON.stringify([c.on, c.mode, c.colors]);
  if (sig !== clubSig) {
    clubSig = sig;
    $("#cl-modes").innerHTML = c.modes.map(m =>
      `<button class="cl-mode${c.on && c.mode === m.id ? " on" : ""}" data-m="${m.id}" title="${esc(m.desc)}"><b>${esc(m.name)}</b><small>${esc(m.desc)}</small></button>`).join("");
    $$("#cl-modes button").forEach(b => b.onclick = () => clubSend({ on: true, mode: b.dataset.m }));
    $("#cl-cols").innerHTML = `<span class="sh-qhead">Colors</span>` + CLUB_COLORS.map(([i, name, tip]) => {
      const pal = i >= 0 && showPalettes[i] ? showPalettes[i].colors : null;
      const dots = pal ? `<span class="sh-qdots">${pal.slice(0, 4).map(x => `<i style="background:rgb(${x.join(",")})"></i>`).join("")}</span>` : "";
      return `<button class="sh-small${c.colors === i ? " on" : ""}" data-c="${i}" title="${esc(tip || name)}">${dots} ${esc(name)}</button>`;
    }).join("");
    $$("#cl-cols button").forEach(b => b.onclick = () => clubSend({ on: true, colors: +b.dataset.c }));
  }
  let note = c.on ? (CLUB_SAYS[c.mode] || "") : "Pick a routine to start. It follows Serato's tempo when Serato is linked, the Mac's mic, or your taps on TAP. With none, the Speed slider sets the tempo.";
  if (c.on && c.auto_build) note += ` Every few phrases it builds up for ${c.build_bars} bars and drops by itself.`;
  if (c.on && micOK && autoMic) note += " Listening on the mic: a big jump in the music drops, a quiet part goes to a break.";
  const n = $("#cl-note");
  if (n.textContent !== note) n.textContent = note;
}

// the beat and bar counter runs smoothly between updates
(function drawClub() {
  requestAnimationFrame(drawClub);
  if (tab !== "show" || !state || !state.club) return;
  const k = clubClock;
  const beats = $$("#cl-beats i"), bars = $$("#cl-bars i");
  if (!k.on) { beats.concat(bars).forEach(i => i.className = ""); $("#cl").style.setProperty("--hit", 0); $("#cl-cpump").style.filter = ""; return; }
  const ph = ((k.phase + (performance.now() - k.at) / 60000 * k.bpm) % 32 + 32) % 32;
  const bar = Math.floor(ph / 4), beat = Math.floor(ph % 4), frac = ph % 1;
  // the whole box kicks on every beat, hardest on the 1
  const hit = Math.max(0, 1 - frac * 3.5);
  const cl = $("#cl");
  cl.style.setProperty("--hit", (hit * (beat === 0 ? 1 : 0.6)).toFixed(3));
  const cpb = $("#cl-cpump");
  cpb.style.filter = cpb.classList.contains("on") ? `brightness(${(0.55 + 0.6 * hit).toFixed(2)})` : "";
  let lab = `Bar ${bar + 1} of 8`;
  if (k.section === "build") { const left = Math.max(0, Math.ceil(32 - ph)); lab = left <= 8 ? `Drop in ${left}…` : `Building · drop in ${Math.ceil(left / 4)} bars`; }
  else if (k.section === "drop") lab = bar === 0 ? "DROP!" : `Bar ${bar + 1} of 8 · the big part`;
  else if (k.section === "break") lab = "Break · tap Build up or DROP to bring it back";
  const bl = $("#cl-barlabel");
  if (bl.textContent !== lab) bl.textContent = lab;
  beats.forEach((i, n) => i.className = n === beat ? (frac < 0.3 ? "hit" : "now") : n < beat ? "done" : "");
  bars.forEach((i, n) => {
    let cls = n === bar ? "now" : n < bar ? "done" : "";
    if (k.section === "build" && n * 4 >= k.buildFrom - 0.01) cls += " build";
    if (k.section === "drop" && n === 0) cls += " drop";
    i.className = cls;
  });
})();

const _renderShowClub = window.renderShow;
window.renderShow = function () { _renderShowClub(); if (tab === "show") renderClub(); };
