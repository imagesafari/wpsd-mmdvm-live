"use strict";
// Renders snapshots pushed by /events. Every value from the logs goes in via
// textContent, never innerHTML.

const $ = (id) => document.getElementById(id);
let snap = null;
let clockSkew = 0;       // hotspot time minus browser time, ms
let lastMessage = 0;     // browser time of the last snapshot
let lastAnnounce = "";

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined && text !== null) e.textContent = text;
  return e;
}

const MODES = ["D-Star", "DMR", "YSF", "P25", "NXDN", "M17", "POCSAG", "FM"];

function mhz(hz) { return hz ? (hz / 1e6).toFixed(4) : ""; }
function nowMs() { return Date.now() + clockSkew; }

function hhmmss(iso) {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}
function dayLabel(iso) {
  const d = new Date(iso), now = new Date();
  return d.toDateString() === now.toDateString() ? "" : d.toLocaleDateString([], { month: "short", day: "numeric" }) + " ";
}
function secs(s) {
  if (s === undefined || s < 0) return "";
  if (s < 60) return s.toFixed(1) + "s";
  const m = Math.floor(s / 60);
  return m + "m" + String(Math.round(s % 60)).padStart(2, "0") + "s";
}
function clock(s) { // whole seconds as m:ss
  s = Math.max(0, Math.floor(s));
  return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
}
function ago(iso) {
  const s = Math.max(0, (nowMs() - new Date(iso).getTime()) / 1000);
  if (s < 60) return Math.floor(s) + " s ago";
  if (s < 3600) return Math.floor(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  return Math.floor(s / 86400) + " d ago";
}

// Same S-meter scale as WPSD: S9 = -93 dBm, 6 dB per S-unit.
function signal(rssi) {
  if (!rssi) return "";
  const avg = rssi.avg, over = avg + 93;
  const s = Math.max(0, Math.min(9, Math.round(over / 6 + 9)));
  return (over > 0 ? `S9+${over}dB` : `S${s}`) + ` (${avg} dBm)`;
}
// WPSD's live caller colour bands.
function berClass(b) { return b >= 5 ? "bad" : b >= 2 ? "warn" : ""; }
function lossClass(l) { return l > 3 ? "bad" : l > 1 ? "warn" : ""; }

function slotLabel(r) { return r.channel.startsWith("DMR Slot ") ? "TS" + r.channel.slice(9) : ""; }
function channelLabel(r) { return r.channel.replace("DMR Slot ", "DMR TS"); }
function targetText(r) {
  let t = r.target;
  if (r.targetName) t += " · " + r.targetName;
  if (r.via) t += " via " + r.via;
  return t;
}
function flagImg(r, cls) {
  const c = r.caller;
  if (!c || !c.flag) return null;
  const img = el("img", cls);
  img.src = "flags/" + c.flag + ".png";
  img.alt = c.flagName || c.flag.toUpperCase();
  img.title = img.alt;
  img.loading = "lazy";
  img.onerror = () => img.remove(); // no flag file: show nothing, as WPSD does
  return img;
}
function placeOf(r) {
  const c = r.caller;
  if (!c) return "";
  return [c.city, c.state, c.country].filter(Boolean).join(", ");
}

// ---- Header -------------------------------------------------------------

function renderHeader(s) {
  const st = s.station;
  $("call").textContent = st.callsign || "—";
  const f = st.duplex ? `RX ${mhz(st.rxHz)} · TX ${mhz(st.txHz)} MHz` : `${mhz(st.rxHz)} MHz simplex`;
  $("freq").textContent = st.rxHz ? f : "";
  const url = st.wpsdUrl || "/";
  $("wpsd").href = url.startsWith("/") ? `${location.protocol}//${location.hostname}${url}` : url;
}

// Each enabled or paused mode, with what it is doing. During RX, TX and standby
// MMDVMHost listens only on the busy mode; the others are "not listening".
function renderModes(s, radio) {
  const ul = $("modes");
  ul.replaceChildren();
  const st = s.station, paused = st.paused || {};
  for (const m of MODES) {
    if (!st.modes[m] && !paused[m]) continue;
    let cls = "mode", label = "listening";
    if (paused[m]) { cls += " m-paused"; label = "paused"; }
    else if (radio.state === "offline") { cls += " m-offline"; label = "offline"; }
    else if (radio.mode === m && (radio.state === "tx" || radio.state === "rx" || radio.state === "standby")) {
      cls += " m-" + radio.state;
      label = radio.state === "tx" ? "TX" : radio.state === "rx" ? "RX" : "standby";
    } else if (radio.state === "tx" || radio.state === "rx" || radio.state === "standby") {
      cls += " m-locked"; label = "not listening";
    }
    const li = el("li", cls);
    li.append(el("span", "dot"));
    li.append(el("span", "mn", m));
    li.append(el("span", "ms", label));
    ul.append(li);
  }
  if (!ul.children.length) ul.append(el("li", "muted", "no modes enabled"));
}

// ---- Now card -------------------------------------------------------------

// The state as the client sees it: standby turns into idle here when its time
// runs out, without waiting for the server.
function effective(radio) {
  if (radio.state === "standby" && new Date(radio.until).getTime() <= nowMs()) {
    return Object.assign({}, radio, { state: "idle", mode: "" });
  }
  return radio;
}

const STATE_TEXT = {
  tx: ["▲", "Transmitting", "network audio going out over RF"],
  rx: ["▼", "Receiving", "a radio keyed up on RF"],
  standby: ["◷", "Standby", ""],
  idle: ["●", "Listening", "on all enabled modes"],
  offline: ["✕", "Offline", "the modem is closed"],
};

function callBlock(r, live) {
  const b = el("div", "call-block");
  const mode = el("div", "big-mode");
  mode.append(el("b", null, r.mode));
  const slot = slotLabel(r);
  mode.append(el("span", null, (slot ? slot + " · " : "") + (r.net ? "network" : "RF")));
  b.append(mode);

  const who = el("div", "who");
  const f = flagImg(r, "flag");
  if (f) who.append(f);
  who.append(el("span", "call", r.call + (r.suffix ? "/" + r.suffix : "")));
  if (r.name) who.append(el("span", "name", r.name));
  const loc = placeOf(r);
  if (loc) who.append(el("span", "loc", loc));
  b.append(who);

  const what = el("div", "what");
  what.append(el("span", null, "→ " + targetText(r)));
  if (!live) {
    what.append(el("span", "k", secs(r.duration) || "—"));
    if (r.net && r.loss >= 0) {
      const l = el("span", lossClass(r.loss)); l.textContent = "loss " + r.loss + "%"; what.append(l);
    }
    if (r.ber >= 0) {
      const x = el("span", berClass(r.ber)); x.textContent = "BER " + r.ber.toFixed(1) + "%"; what.append(x);
    }
    if (r.rssi) what.append(el("span", "k", signal(r.rssi)));
  }
  b.append(what);
  return b;
}

function renderNow(s) {
  const radio = effective(s.radio);
  const [glyph, word, sub] = STATE_TEXT[radio.state] || STATE_TEXT.idle;
  const card = $("now");
  card.className = "now st-" + radio.state;

  const head = $("now-state");
  head.querySelector(".glyph").textContent = glyph;
  let label = word + (radio.mode ? ": " + radio.mode : "");
  if (radio.state === "standby") label += " — listening for " + radio.mode + " only";
  else if (radio.state === "idle" && !s.modem.known) label += " — modem state not in the logs read so far";
  else if (sub) label += " — " + sub;
  head.querySelector(".label").textContent = label;

  const body = $("now-body");
  body.replaceChildren();
  const live = radio.state === "tx" || radio.state === "rx";
  body.classList.toggle("dim", !live);
  if (live) {
    for (const c of radio.calls) body.append(callBlock(c, true));
  } else if (radio.last) {
    body.append(callBlock(radio.last, false));
  } else {
    body.append(el("div", "muted", "No transmissions in the logs read so far."));
  }

  const foot = $("now-foot");
  foot.replaceChildren();
  const me = (s.station.callsign || "").toUpperCase();
  const keyedByMe = live && radio.calls.some((c) => c.call.toUpperCase() === me && !c.net);
  if (keyedByMe && radio.lastOther) {
    // WPSD's "Last Caller ID": who you are probably answering.
    foot.append("Last caller before you: ");
    foot.append(el("b", null, radio.lastOther.call + (radio.lastOther.name ? " (" + radio.lastOther.name + ")" : "")));
    foot.append(" " + ago(radio.lastOther.lastSeen));
  } else if (!live && radio.last) {
    foot.append("Last transmission, " + ago(radio.last.lastSeen) + " on " + channelLabel(radio.last) + ".");
  }

  // Tab title and icon follow the radio, so a background tab still shows activity.
  if (live) {
    const c = radio.calls[0];
    document.title = (radio.state === "tx" ? "▲ " : "▼ ") + c.call + " · " + c.mode;
  } else {
    document.title = (s.station.callsign ? s.station.callsign + " " : "") + "Hotspot";
  }
  setFavicon(radio.state);

  const say = live ? `${word} ${radio.mode}, ${radio.calls.map((c) => c.call).join(" and ")}` : label;
  if (say !== lastAnnounce) { $("announce").textContent = say; lastAnnounce = say; }
  tickNow(radio);
  return radio;
}

function tickNow(radio) {
  const d = $("now-detail");
  if (radio.state === "tx" || radio.state === "rx") {
    const start = Math.min(...radio.calls.map((c) => new Date(c.start).getTime()));
    d.textContent = clock((nowMs() - start) / 1000);
  } else if (radio.state === "standby") {
    d.textContent = clock((new Date(radio.until).getTime() - nowMs()) / 1000) + " left";
  } else {
    d.textContent = "";
  }
}

// The tab icon is icon.svg (a radio tower) filled with the state colour.
const FAVICON_COLOR = { tx: "#d92d20", rx: "#1a7f37", standby: "#b54708", idle: "#475467", offline: "#98a2b3" };
const ICON = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="COLOR"/>' +
  '<g fill="none" stroke="#fff" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">' +
  '<path d="M12.5 8.5a5 5 0 0 0 0 7M19.5 8.5a5 5 0 0 1 0 7"/><path d="M9.2 5.2a9.5 9.5 0 0 0 0 13.6M22.8 5.2a9.5 9.5 0 0 1 0 13.6"/>' +
  '<path d="M16 15l-3.6 11.5M16 15l3.6 11.5M13.5 22.5h5"/></g><circle cx="16" cy="12" r="2.3" fill="#fff"/></svg>';
let lastFavicon = "";
function setFavicon(state) {
  if (state === lastFavicon) return;
  lastFavicon = state;
  $("favicon").href = "data:image/svg+xml," + encodeURIComponent(ICON.replace("COLOR", FAVICON_COLOR[state] || FAVICON_COLOR.idle));
}

// ---- Links, last heard, footer ---------------------------------------------

function renderLinks(s) {
  const ul = $("links");
  ul.replaceChildren();
  if (!s.links.length) { ul.append(el("li", "muted", "none yet")); return; }
  for (const l of s.links) {
    const li = el("li");
    li.append(el("span", "state" + (l.up ? " up" : "")));
    li.append(el("b", null, l.name));
    li.append(el("span", l.up ? null : "muted", l.target || (l.up ? "up" : "not linked")));
    li.title = "since " + dayLabel(l.since) + hhmmss(l.since);
    ul.append(li);
  }
}

function renderHeard(s) {
  const tb = $("heard");
  tb.replaceChildren();
  if (!s.heard.length) {
    const tr = el("tr"); const td = el("td", "muted", "no calls yet"); td.colSpan = 9; tr.append(td); tb.append(tr);
    return;
  }
  for (const r of s.heard) {
    // Each cell carries a c-* class: on phones the CSS lays the row out as a card.
    const tr = el("tr", r.active ? "active" + (r.net ? " tx" : "") : "");
    tr.append(el("td", "c-time", dayLabel(r.lastSeen) + hhmmss(r.lastSeen)));
    tr.append(el("td", "c-mode", channelLabel(r)));
    const c = el("td", "c-call call-cell");
    const f = flagImg(r, "tflag");
    if (f) c.append(f);
    c.append(el("b", null, r.call + (r.suffix ? "/" + r.suffix : "")));
    if (r.name) c.append(el("span", "sub", r.name));
    const loc = placeOf(r);
    if (loc) c.title = loc;
    tr.append(c);
    tr.append(el("td", "c-target", targetText(r)));
    tr.append(el("td", "c-src", r.net ? "Net" : "RF"));
    const dur = el("td", "c-dur num");
    if (r.active) { dur.classList.add("timer"); dur.dataset.start = r.start; }
    else dur.textContent = r.reason === "watchdog" || r.reason === "timeout" ? "timeout" : secs(r.duration);
    tr.append(dur);
    const loss = el("td", "c-loss num", r.net && r.loss >= 0 ? r.loss + "%" : "");
    if (r.net && r.loss >= 0 && lossClass(r.loss)) loss.classList.add(lossClass(r.loss));
    tr.append(loss);
    const ber = el("td", "c-ber num", r.ber >= 0 ? r.ber.toFixed(1) + "%" : "");
    if (r.ber >= 0 && berClass(r.ber)) ber.classList.add(berClass(r.ber));
    tr.append(ber);
    tr.append(el("td", "c-sig", signal(r.rssi)));
    tb.append(tr);
  }
}

function renderSys(s) {
  const y = s.sys, h = s.host;
  const foot = $("sys");
  foot.replaceChildren();
  const parts = [];
  if (h.hostname) parts.push(h.hostname);
  parts.push("hotspot time " + new Date(nowMs()).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }));
  if (h.model) parts.push(h.model);
  if (h.os) parts.push(h.os);
  parts.forEach((p, i) => { if (i) foot.append(" · "); foot.append(p); });
  if (y.tempC) {
    // °F and °C, coloured at WPSD's 60 °C and 80 °C marks.
    foot.append(" · ");
    const t = el("span", y.tempC >= 80 ? "t-hot" : y.tempC >= 60 ? "t-warm" : "",
      `${Math.round(y.tempC * 9 / 5 + 32)} °F / ${y.tempC.toFixed(1)} °C`);
    foot.append(t);
  }
  const more = [`CPU ${y.cpuPct.toFixed(0)}%`, `load ${y.load1.toFixed(2)}`];
  if (y.memTotalMB) more.push(`mem ${y.memUsedMB}/${y.memTotalMB} MB`);
  if (y.uptimeS) more.push(`up ${Math.floor(y.uptimeS / 86400)}d ${Math.floor(y.uptimeS % 86400 / 3600)}h`);
  if (s.modem.info) more.push(`modem ${s.modem.info}`);
  if (h.wpsd) more.push(`WPSD ${h.wpsd}`);
  for (const m of more) foot.append(" · " + m);
}

function render(s) {
  snap = s;
  clockSkew = new Date(s.now).getTime() - Date.now();
  lastMessage = Date.now();
  renderHeader(s);
  const radio = renderNow(s);
  renderModes(s, radio);
  renderLinks(s);
  renderHeard(s);
  renderSys(s);
  tick();
}

// Timers run in the browser; the server sends nothing while a call runs.
let lastEffective = "";
function tick() {
  if (!snap) return;
  const radio = effective(snap.radio);
  if (radio.state !== lastEffective) { // standby ran out: redraw the card and modes
    lastEffective = radio.state;
    renderNow(snap);
    renderModes(snap, radio);
  }
  tickNow(radio);
  for (const t of document.querySelectorAll(".timer")) {
    t.textContent = secs((nowMs() - new Date(t.dataset.start).getTime()) / 1000);
  }
  const stale = $("stale");
  if (!$("offline-banner").hidden && lastMessage) stale.textContent = "Last update " + ago(new Date(lastMessage + clockSkew).toISOString()) + ".";
}
setInterval(tick, 1000);

function connect() {
  const es = new EventSource("events");
  const conn = $("conn");
  es.onopen = () => {
    conn.textContent = "live"; conn.className = "pill on";
    $("offline-banner").hidden = true; document.body.classList.remove("stale");
  };
  es.onmessage = (e) => render(JSON.parse(e.data));
  es.onerror = () => {
    conn.textContent = "reconnecting"; conn.className = "pill bad";
    $("offline-banner").hidden = false; document.body.classList.add("stale");
  };
}
connect();
