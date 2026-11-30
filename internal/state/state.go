// Package state holds what the live view shows: recent calls, calls in progress,
// links, modem state and host facts. Log followers feed it events; the web layer
// reads snapshots.
package state

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/gateway"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/lookup"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/mmdvm"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/sysinfo"
)

// Row is one entry in the last-heard list: the newest transmission of one
// station on one channel from one source (RF or network), as WPSD's
// getLastHeard() keys it (callsign, mode, D-Star suffix, source).
type Row struct {
	Channel    string         `json:"channel"` // "D-Star", "DMR Slot 2", "YSF", ...
	Mode       string         `json:"mode"`
	Call       string         `json:"call"`
	Suffix     string         `json:"suffix,omitempty"`
	Name       string         `json:"name,omitempty"`
	Caller     *lookup.Caller `json:"caller,omitempty"` // name, location and flag, as WPSD's live caller view
	Target     string         `json:"target"`
	TargetName string         `json:"targetName,omitempty"`
	Via        string         `json:"via,omitempty"`
	Net        bool           `json:"net"`
	Late       bool           `json:"late,omitempty"`
	Start      time.Time      `json:"start"`
	LastSeen   time.Time      `json:"lastSeen"` // time of the newest log line for this call
	Active     bool           `json:"active"`
	Duration   float64        `json:"duration"` // seconds; -1 unknown
	Loss       int            `json:"loss"`     // percent; -1 unknown
	BER        float64        `json:"ber"`      // percent; -1 unknown
	RSSI       *mmdvm.RSSI    `json:"rssi,omitempty"`
	Reason     string         `json:"reason,omitempty"` // "lost", "watchdog", "timeout"
}

func (r *Row) key() string {
	src := "RF"
	if r.Net {
		src = "Net"
	}
	return r.Call + "#" + r.Channel + "#" + r.Suffix + "#" + src
}

// Link is one network link or login.
type Link struct {
	Name   string    `json:"name"`
	Up     bool      `json:"up"`
	Target string    `json:"target,omitempty"`
	Since  time.Time `json:"since"`
}

// Modem is the MMDVM modem as MMDVMHost reports it. Known is false until the
// logs say whether it was opened or closed (MMDVMHost may have started before the
// oldest log we read).
type Modem struct {
	Known bool      `json:"known"`
	Open  bool      `json:"open"`
	Info  string    `json:"info,omitempty"`
	Since time.Time `json:"since"`
}

// Station is the hotspot's own configuration.
type Station struct {
	Callsign string          `json:"callsign"`
	ID       string          `json:"id"`
	RXHz     int64           `json:"rxHz"`
	TXHz     int64           `json:"txHz"`
	Duplex   bool            `json:"duplex"`
	Modes    map[string]bool `json:"modes"`
	DStarMod string          `json:"dstarModule,omitempty"`
	WPSDURL  string          `json:"wpsdUrl"`
	Hang     Hang            `json:"hang"`   // mode-hang seconds from the config
	Paused   map[string]bool `json:"paused"` // modes paused in WPSD (/etc/<mode>_paused)
}

// Snapshot is what /api/status and the event stream send.
type Snapshot struct {
	Seq     uint64         `json:"seq"`
	Now     time.Time      `json:"now"`
	Station Station        `json:"station"`
	Host    sysinfo.Static `json:"host"`
	Sys     sysinfo.Live   `json:"sys"`
	Modem   Modem          `json:"modem"`
	Radio   Radio          `json:"radio"`
	Links   []Link         `json:"links"`
	Heard   []Row          `json:"heard"`
}

// State is safe for concurrent use.
type State struct {
	MaxRows int
	Callers *lookup.Callers
	TGs     lookup.TGNames

	lookups atomic.Bool // name lookups on; off while backfilling

	mu      sync.Mutex
	seq     uint64
	station Station
	host    sysinfo.Static
	sys     sysinfo.Live
	modem   Modem
	links   map[string]*Link // key "<source>/<name>"
	rows    []*Row           // newest first
	active  map[string]*Row  // channel → row in progress
	changed chan struct{}
}

// New returns an empty State.
func New(maxRows int) *State {
	if maxRows <= 0 {
		maxRows = 50
	}
	return &State{
		MaxRows: maxRows,
		links:   map[string]*Link{},
		active:  map[string]*Row{},
		changed: make(chan struct{}, 1),
	}
}

// Changed delivers a value after any change; it coalesces bursts.
func (s *State) Changed() <-chan struct{} { return s.changed }

func (s *State) bump() {
	s.seq++
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// SetStation records the hotspot configuration.
func (s *State) SetStation(st Station, host sysinfo.Static) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.station, s.host = st, host
	s.bump()
}

// UpdateStation replaces the station configuration and keeps the host facts.
func (s *State) UpdateStation(st Station) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.station = st
	s.bump()
}

// SetSys records the latest host sample.
func (s *State) SetSys(l sysinfo.Live) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sys = l
	s.bump()
}

// EnableLookups turns on operator-name lookups for new rows and fills in names
// for the rows already held. Call it after backfilling, so the startup replay of
// two days of logs does not scan the ID file once per callsign.
func (s *State) EnableLookups() {
	s.lookups.Store(true)
	if s.Callers == nil {
		return
	}
	s.mu.Lock()
	var calls []string
	for _, r := range s.rows {
		if r.Caller == nil && lookupable(r.Call) {
			calls = append(calls, r.Call)
		}
	}
	s.mu.Unlock()
	found := map[string]lookup.Caller{}
	for _, c := range calls { // file scans run without the lock held
		found[c] = s.Callers.Lookup(c)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rows {
		if c, ok := found[r.Call]; ok && r.Caller == nil {
			setCaller(r, c)
		}
	}
	s.bump()
}

func setCaller(r *Row, c lookup.Caller) {
	if c == (lookup.Caller{}) {
		return
	}
	cp := c
	r.Caller, r.Name = &cp, c.Name
}

func lookupable(call string) bool {
	return !isNumeric(call) && call != "PARROT" && call != "MMDVM" && call != ""
}

// ApplyMMDVM folds one MMDVMHost event into the state.
func (s *State) ApplyMMDVM(ev mmdvm.Event) {
	display(&ev)
	var who lookup.Caller
	if (ev.Kind == mmdvm.KindStart || ev.Kind == mmdvm.KindEnd) && s.lookups.Load() && s.Callers != nil && lookupable(ev.Call) {
		who = s.Callers.Lookup(ev.Call) // may scan the user file; not under the lock
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev.Kind {
	case mmdvm.KindModemOpen:
		s.modem.Known, s.modem.Open, s.modem.Since = true, true, ev.Time
		s.endAll(ev.Time)
	case mmdvm.KindModemClose:
		s.modem.Known, s.modem.Open, s.modem.Since = true, false, ev.Time
		s.endAll(ev.Time)
	case mmdvm.KindModemInfo:
		s.modem.Info = ev.Text
	case mmdvm.KindDStarLink:
		l := s.link("MMDVM/D-Star")
		l.Name, l.Since = "D-Star", ev.Time
		t := strings.TrimSpace(ev.Text)
		if rest, ok := strings.CutPrefix(t, "Linked to "); ok {
			l.Up, l.Target = true, strings.TrimSpace(rest)
		} else {
			l.Up, l.Target = false, t
		}
	case mmdvm.KindStart:
		s.start(ev, who)
	case mmdvm.KindEnd:
		s.end(ev, who)
	case mmdvm.KindChannelEnd:
		if r := s.active[ev.Channel()]; r != nil && r.Net == ev.Net {
			finish(r, ev)
			delete(s.active, ev.Channel())
		}
	default:
		return
	}
	s.bump()
}

// ApplyGateway folds one gateway event into the state.
func (s *State) ApplyGateway(src gateway.Source, ev gateway.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := string(src) + "/"
	if ev.Name == gateway.AllLinks {
		for k := range s.links {
			if strings.HasPrefix(k, prefix) {
				delete(s.links, k)
			}
		}
		s.bump()
		return
	}
	l := s.link(prefix + ev.Name)
	l.Name, l.Up, l.Target, l.Since = ev.Name, ev.Up, ev.Target, ev.Time
	s.bump()
}

func (s *State) link(k string) *Link {
	l := s.links[k]
	if l == nil {
		l = &Link{}
		s.links[k] = l
	}
	return l
}

// display applies WPSD's renames, so rows read the same as on the WPSD dashboard.
func display(ev *mmdvm.Event) {
	if ev.Net && (ev.Mode == "P25" || ev.Mode == "NXDN") && ev.Target == "TG 10" {
		ev.Call = "PARROT"
	}
	if ev.Net && ev.Mode == "P25" && ev.Call == "10999" {
		ev.Call = "MMDVM"
	}
}

func (s *State) newRow(ev mmdvm.Event, who lookup.Caller) *Row {
	r := &Row{
		Channel: ev.Channel(), Mode: ev.Mode, Call: ev.Call, Suffix: ev.Suffix,
		Target: ev.Target, Via: ev.Via, Net: ev.Net, Late: ev.Late,
		Start: ev.Time, LastSeen: ev.Time, Duration: -1, Loss: -1, BER: -1,
	}
	setCaller(r, who)
	if ev.Mode == "DMR" && s.TGs != nil && strings.HasPrefix(ev.Target, "TG ") {
		r.TargetName = s.TGs.Name(ev.Target)
	}
	return r
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (s *State) start(ev mmdvm.Event, who lookup.Caller) {
	ch := ev.Channel()
	if cur := s.active[ch]; cur != nil {
		if cur.Call == ev.Call && cur.Net == ev.Net && cur.Suffix == ev.Suffix {
			// Late entry or a second header for the call already running.
			cur.LastSeen = ev.Time
			if ev.Via != "" {
				cur.Via = ev.Via
			}
			return
		}
		// A new call on the channel ends the old one without an end line.
		cur.Active = false
		delete(s.active, ch)
	}
	r := s.newRow(ev, who)
	r.Active = true
	s.put(r)
	s.active[ch] = r
}

func (s *State) end(ev mmdvm.Event, who lookup.Caller) {
	ch := ev.Channel()
	r := s.active[ch]
	if r == nil || r.Call != ev.Call || r.Net != ev.Net || r.Suffix != ev.Suffix {
		// No start line seen (log began mid-call, or start was filtered):
		// the end line alone makes the row, as it does in WPSD.
		r = s.newRow(ev, who)
		r.Start = ev.Time
		if ev.Duration > 0 {
			r.Start = ev.Time.Add(-time.Duration(ev.Duration * float64(time.Second)))
		}
		s.put(r)
	} else {
		delete(s.active, ch)
	}
	r.Target = ev.Target
	finish(r, ev)
}

func finish(r *Row, ev mmdvm.Event) {
	r.Active = false
	r.LastSeen = ev.Time
	r.Duration, r.Loss, r.BER, r.RSSI, r.Reason = ev.Duration, ev.Loss, ev.BER, ev.RSSI, ev.Reason
	if r.Duration < 0 && !r.Start.IsZero() {
		r.Duration = ev.Time.Sub(r.Start).Seconds()
	}
}

// put inserts r at the top, replacing the older row with the same key.
func (s *State) put(r *Row) {
	k := r.key()
	out := make([]*Row, 0, len(s.rows)+1)
	out = append(out, r)
	for _, o := range s.rows {
		if o.key() != k {
			out = append(out, o)
		}
	}
	if len(out) > s.MaxRows {
		out = out[:s.MaxRows]
	}
	s.rows = out
}

func (s *State) endAll(t time.Time) {
	for ch, r := range s.active {
		r.Active = false
		r.LastSeen = t
		if r.Duration < 0 {
			r.Duration = t.Sub(r.Start).Seconds()
		}
		r.Reason = "modem"
		delete(s.active, ch)
	}
}

// Snapshot copies the state.
func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	snap := Snapshot{
		Seq: s.seq, Now: now, Station: s.station, Host: s.host,
		Sys: s.sys, Modem: s.modem, Radio: s.radio(now),
		Heard: make([]Row, 0, len(s.rows)),
		Links: make([]Link, 0, len(s.links)),
	}
	for _, r := range s.rows {
		snap.Heard = append(snap.Heard, *r)
	}
	keys := make([]string, 0, len(s.links))
	for k := range s.links {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		snap.Links = append(snap.Links, *s.links[k])
	}
	return snap
}
