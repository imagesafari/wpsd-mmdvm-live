package state

import (
	"strconv"
	"strings"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/ini"
)

// Hang holds MMDVMHost's mode-hang times: how long it stays locked to a mode
// after a transmission ends before it listens on every mode again.
type Hang struct {
	RF  map[string]int `json:"rf"`  // mode → seconds after an RF transmission
	Net map[string]int `json:"net"` // mode → seconds after a network transmission
}

// hangSections maps our mode names to the MMDVMHost config sections that hold
// each mode's RF and network ModeHang.
var hangSections = map[string][2]string{
	"D-Star": {"D-Star", "D-Star Network"},
	"DMR":    {"DMR", "DMR Network"},
	"YSF":    {"System Fusion", "System Fusion Network"},
	"P25":    {"P25", "P25 Network"},
	"NXDN":   {"NXDN", "NXDN Network"},
	"M17":    {"M17", "M17 Network"},
}

// HangFromConfig reads the hang times the way MMDVMHost itself does (Conf.cpp),
// because MMDVMHost decides when the radio listens on every mode again:
//   - defaults: 10 s after an RF call, 3 s after a network call;
//   - [General] ModeHang sets both; RFModeHang and NetModeHang set one group;
//   - each mode's own ModeHang ([DMR] for RF, [DMR Network] for network) wins,
//     because those sections come after [General] in the file.
//
// MMDVMHost applies [General]'s keys in file order; when ModeHang and
// RFModeHang/NetModeHang are both set we assume ModeHang comes first, as in the
// stock MMDVM.ini. (WPSD's dashboard uses a different order; see radio_test.go.)
func HangFromConfig(cfg ini.File) Hang {
	num := func(sec, key string) (int, bool) {
		v, err := strconv.Atoi(cfg.Get(sec, key, ""))
		return v, err == nil && v >= 0
	}
	rfDef, netDef := 10, 3
	if v, ok := num("General", "ModeHang"); ok {
		rfDef, netDef = v, v
	}
	if v, ok := num("General", "RFModeHang"); ok {
		rfDef = v
	}
	if v, ok := num("General", "NetModeHang"); ok {
		netDef = v
	}
	h := Hang{RF: map[string]int{}, Net: map[string]int{}}
	for mode, secs := range hangSections {
		h.RF[mode], h.Net[mode] = rfDef, netDef
		if v, ok := num(secs[0], "ModeHang"); ok {
			h.RF[mode] = v
		}
		if v, ok := num(secs[1], "ModeHang"); ok {
			h.Net[mode] = v
		}
	}
	return h
}

func (h Hang) seconds(mode string, net bool) int {
	m := h.RF
	if net {
		m = h.Net
	}
	if v, ok := m[mode]; ok {
		return v
	}
	if net {
		return 3
	}
	return 10
}

// Radio is what the hotspot's radio is doing right now, as WPSD's
// "Trx" cell shows it.
type Radio struct {
	// State is one of:
	//   "tx"      the hotspot is transmitting network traffic over RF
	//   "rx"      the hotspot is receiving a radio on RF
	//   "standby" a transmission ended; MMDVMHost listens only on Mode until Until
	//   "idle"    listening on every enabled mode
	//   "offline" the modem is closed
	State string    `json:"state"`
	Mode  string    `json:"mode,omitempty"`
	Until time.Time `json:"until,omitempty"` // end of standby
	// Calls in progress (two for DMR when both slots are busy); TX calls first.
	Calls []Row `json:"calls"`
	// The most recent transmission, shown dimmed when nothing is on the air.
	Last *Row `json:"last,omitempty"`
	// The most recent transmission by someone other than this station: while you
	// are keyed up, the one you are probably answering (WPSD's "Last Caller ID").
	LastOther *Row `json:"lastOther,omitempty"`
}

// radio works out Radio from the rows and the modem. Caller holds s.mu.
func (s *State) radio(now time.Time) Radio {
	r := Radio{State: "idle", Calls: []Row{}}
	var last, other *Row
	for _, row := range s.rows {
		if last == nil || row.LastSeen.After(last.LastSeen) {
			last = row
		}
		if !strings.EqualFold(row.Call, s.station.Callsign) && (other == nil || row.LastSeen.After(other.LastSeen)) {
			other = row
		}
		if row.Active {
			r.Calls = append(r.Calls, *row)
		}
	}
	if last != nil {
		cp := *last
		r.Last = &cp
	}
	if other != nil {
		cp := *other
		r.LastOther = &cp
	}
	if s.modem.Known && !s.modem.Open {
		r.State = "offline"
		return r
	}
	// TX wins over RX, as on WPSD: network traffic keyed the hotspot's transmitter.
	for i := range r.Calls {
		if r.Calls[i].Net {
			r.State, r.Mode = "tx", r.Calls[i].Mode
		}
	}
	if r.State == "idle" && len(r.Calls) > 0 {
		r.State, r.Mode = "rx", r.Calls[0].Mode
	}
	// TX calls first.
	for i := 1; i < len(r.Calls); i++ {
		for j := i; j > 0 && r.Calls[j].Net && !r.Calls[j-1].Net; j-- {
			r.Calls[j], r.Calls[j-1] = r.Calls[j-1], r.Calls[j]
		}
	}
	if r.State != "idle" || last == nil {
		return r
	}
	until := last.LastSeen.Add(time.Duration(s.station.Hang.seconds(last.Mode, last.Net)) * time.Second)
	if now.Before(until) {
		r.State, r.Mode, r.Until = "standby", last.Mode, until
	}
	return r
}
