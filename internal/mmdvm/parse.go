// Package mmdvm turns MMDVMHost log lines into call and modem events.
//
// The message formats come from g4klx/MMDVMHost (DMRSlot.cpp, DStarControl.cpp,
// YSFControl.cpp, P25Control.cpp, NXDNControl.cpp, M17Control.cpp) and from the
// WPSD build's real logs, which add a BER field to some network end lines.
package mmdvm

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/logline"
)

// Kind says what an Event means.
type Kind int

const (
	KindNone       Kind = iota
	KindStart           // a transmission started (header, late entry, first voice)
	KindEnd             // a transmission ended normally or was lost; Call is set
	KindChannelEnd      // watchdog or timeout: ends whatever is active on the channel
	KindModemOpen       // "Opening the MMDVM"
	KindModemClose      // "Closing the MMDVM"
	KindModemInfo       // "MMDVM protocol version: N, description: ..."; Text holds the description
	KindDStarLink       // `D-Star link status set to "..."`; Text holds the status
)

// Event is one meaningful MMDVMHost log line.
type Event struct {
	Time     time.Time
	Kind     Kind
	Mode     string // "D-Star", "DMR", "YSF", "P25", "NXDN", "M17"
	Slot     int    // DMR slot (1 or 2), else 0
	Net      bool   // network (true) or RF (false)
	Late     bool   // late entry
	Call     string // source callsign or ID
	Suffix   string // D-Star suffix ("ECHO", "INFO", ...)
	Target   string // "TG 6", "CQCQCQ", "DG-ID 0", ...
	Via      string // D-Star "via" reflector, YSF "at" reflector
	Duration float64
	Loss     int     // percent; -1 when absent
	BER      float64 // percent; -1 when absent
	RSSI     *RSSI
	Reason   string // KindEnd/KindChannelEnd: "", "lost", "watchdog", "timeout"
	Text     string
}

// RSSI is the min/max/avg triple MMDVMHost prints, in dBm.
type RSSI struct {
	Min int `json:"min"`
	Max int `json:"max"`
	Avg int `json:"avg"`
}

// Channel identifies where a call runs: the mode, plus the slot for DMR.
func (e Event) Channel() string {
	if e.Mode == "DMR" {
		return "DMR Slot " + strconv.Itoa(e.Slot)
	}
	return e.Mode
}

var (
	reStart = regexp.MustCompile(`^received (RF|network) (voice header|header|late entry|voice transmission|transmission|data) from (.+?) to (.+)$`)
	reEnd   = regexp.MustCompile(`^(?:received (RF|network) end of (?:voice )?transmission|(network) end of transmission|(?:RF voice )?(transmission lost)) from (.+?) to (.+?)(, .*)?$`)
	reChan  = regexp.MustCompile(`^(RF|network) (user has timed out|watchdog has expired)(, .*)?$`)
	reRSSI  = regexp.MustCompile(`^RSSI: (-?\d+)/(-?\d+)/(-?\d+) ?dBm$`)
	reDLink = regexp.MustCompile(`^D-Star link status set to "(.*)"$`)
	reModem = regexp.MustCompile(`^MMDVM protocol version: \d+, description: (.*)$`)
)

// lines that look like calls but are not, from WPSD's own skip list and MMDVMHost.
var skip = []string{
	"non repeater RF header", "invalid access", "wrong repeater", "rejected",
	"CSBK", "Talker Alias", "overflow", "text Data", "unhandled", "TSDU", "total frames",
}

// isData reports DMR/P25/NXDN data transfers, which are not voice calls. The one
// "data" line that is a call is WPSD's YSF network start ("received network data from").
func isData(mode, rest string) bool {
	if mode == "YSF" && strings.HasPrefix(rest, "received network data from") {
		return false
	}
	return strings.Contains(rest, " data") || strings.Contains(rest, "data ")
}

// Parse returns the event for one raw log line, and false when the line carries none.
func Parse(raw string) (Event, bool) {
	l, ok := logline.Parse(raw)
	if !ok {
		return Event{}, false
	}
	return FromLine(l)
}

// FromLine is Parse for an already split line.
func FromLine(l logline.Line) (Event, bool) {
	msg := l.Msg
	ev := Event{Time: l.Time, Loss: -1, BER: -1, Duration: -1}

	switch {
	case msg == "Opening the MMDVM":
		ev.Kind = KindModemOpen
		return ev, true
	case msg == "Closing the MMDVM":
		ev.Kind = KindModemClose
		return ev, true
	}
	if m := reModem.FindStringSubmatch(msg); m != nil {
		ev.Kind, ev.Text = KindModemInfo, strings.TrimSpace(m[1])
		return ev, true
	}
	if m := reDLink.FindStringSubmatch(msg); m != nil {
		ev.Kind, ev.Text = KindDStarLink, strings.TrimSpace(m[1])
		return ev, true
	}
	if l.Level != 'M' {
		return Event{}, false
	}

	mode, slot, rest, ok := splitMode(msg)
	if !ok {
		return Event{}, false
	}
	for _, s := range skip {
		if strings.Contains(rest, s) {
			return Event{}, false
		}
	}
	if isData(mode, rest) {
		return Event{}, false
	}
	ev.Mode, ev.Slot = mode, slot

	if m := reStart.FindStringSubmatch(rest); m != nil {
		// DMR "data" is handled by the skip list; YSF "received network data from"
		// is the WPSD YSF network start line.
		ev.Kind = KindStart
		ev.Net = m[1] == "network"
		ev.Late = m[2] == "late entry"
		setCall(&ev, m[3])
		setTarget(&ev, m[4])
		return ev, true
	}
	if m := reEnd.FindStringSubmatch(rest); m != nil {
		ev.Kind = KindEnd
		ev.Net = m[1] == "network" || m[2] == "network"
		if m[3] != "" {
			ev.Reason = "lost"
		}
		setCall(&ev, m[4])
		setTarget(&ev, m[5])
		setTail(&ev, m[6])
		return ev, true
	}
	if m := reChan.FindStringSubmatch(rest); m != nil {
		ev.Kind = KindChannelEnd
		ev.Net = m[1] == "network"
		if strings.HasPrefix(m[2], "user") {
			ev.Reason = "timeout"
		} else {
			ev.Reason = "watchdog"
		}
		setTail(&ev, m[3])
		return ev, true
	}
	return Event{}, false
}

func splitMode(msg string) (mode string, slot int, rest string, ok bool) {
	i := strings.Index(msg, ", ")
	if i < 0 {
		return "", 0, "", false
	}
	head, rest := msg[:i], msg[i+2:]
	switch head {
	case "D-Star", "YSF", "P25", "NXDN", "M17":
		return head, 0, rest, true
	case "DMR Slot 1":
		return "DMR", 1, rest, true
	case "DMR Slot 2":
		return "DMR", 2, rest, true
	}
	return "", 0, "", false
}

func setCall(ev *Event, s string) {
	if ev.Mode == "D-Star" {
		if i := strings.IndexByte(s, '/'); i >= 0 {
			ev.Suffix = strings.TrimSpace(s[i+1:])
			s = s[:i]
		}
	}
	if ev.Mode == "M17" {
		if i := strings.LastIndexByte(s, '/'); i >= 0 {
			s = s[i+1:]
		}
	}
	ev.Call = strings.TrimSpace(s)
}

func setTarget(ev *Event, s string) {
	s = strings.Join(strings.Fields(s), " ")
	for _, sep := range []string{" via ", " at "} {
		if i := strings.Index(s, sep); i >= 0 {
			ev.Via = strings.TrimSpace(s[i+len(sep):])
			s = s[:i]
			break
		}
	}
	ev.Target = strings.TrimSpace(s)
}

// setTail reads ", 5.2 seconds, 0% packet loss, BER: 0.0%, RSSI: -47/-47/-47 dBm".
func setTail(ev *Event, tail string) {
	for _, f := range strings.Split(tail, ",") {
		f = strings.TrimSpace(f)
		switch {
		case f == "":
		case strings.HasSuffix(f, " seconds"):
			if v, err := strconv.ParseFloat(strings.TrimSuffix(f, " seconds"), 64); err == nil {
				ev.Duration = v
			}
		case strings.HasSuffix(f, "% packet loss"):
			if v, err := strconv.Atoi(strings.TrimSuffix(f, "% packet loss")); err == nil {
				ev.Loss = v
			}
		case strings.HasPrefix(f, "BER: "):
			if v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimPrefix(f, "BER: "), "%"), 64); err == nil {
				ev.BER = v
			}
		default:
			if m := reRSSI.FindStringSubmatch(f); m != nil {
				a, _ := strconv.Atoi(m[1])
				b, _ := strconv.Atoi(m[2])
				c, _ := strconv.Atoi(m[3])
				ev.RSSI = &RSSI{Min: a, Max: b, Avg: c}
			}
		}
	}
}
