package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/ini"
)

func cfgFrom(t *testing.T, body string) ini.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mmdvmhost")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := ini.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestHangFromConfig(t *testing.T) {
	// Per-mode values win over the general RF/Net defaults (WPSD's config shape).
	h := HangFromConfig(cfgFrom(t, "[General]\nRFModeHang=300\nNetModeHang=300\n[DMR]\nModeHang=20\n[DMR Network]\nModeHang=7\n[System Fusion]\nModeHang=15\n"))
	for _, c := range []struct {
		mode string
		net  bool
		want int
	}{{"DMR", false, 20}, {"DMR", true, 7}, {"YSF", false, 15}, {"YSF", true, 300}, {"P25", false, 300}} {
		if got := h.seconds(c.mode, c.net); got != c.want {
			t.Errorf("%s net=%v: %d want %d", c.mode, c.net, got, c.want)
		}
	}
	// MMDVMHost (Conf.cpp): [General] ModeHang sets both groups, RFModeHang after
	// it overrides RF, and a mode's own section wins over both. (WPSD's dashboard
	// would let [General] ModeHang win; MMDVMHost is what the radio follows.)
	h = HangFromConfig(cfgFrom(t, "[General]\nModeHang=4\nRFModeHang=300\n[DMR]\nModeHang=20\n"))
	if h.seconds("DMR", false) != 20 || h.seconds("P25", false) != 300 || h.seconds("P25", true) != 4 {
		t.Errorf("precedence: %+v", h)
	}
	// Nothing set: MMDVMHost's defaults, 10 s after RF and 3 s after network.
	h = HangFromConfig(cfgFrom(t, "[General]\n"))
	if h.seconds("D-Star", false) != 10 || h.seconds("DMR", true) != 3 {
		t.Errorf("defaults: %+v", h)
	}
}

func newStation(t *testing.T) *State {
	s := New(10)
	s.UpdateStation(Station{Callsign: "N0CALL", Hang: HangFromConfig(cfgFrom(t, "[DMR]\nModeHang=20\n[DMR Network]\nModeHang=20\n[System Fusion]\nModeHang=20\n"))})
	return s
}

func radioAt(s *State, at string) Radio {
	t, _ := time.Parse("2006-01-02 15:04:05", at)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.radio(t)
}

func TestRadioStates(t *testing.T) {
	s := newStation(t)
	if r := radioAt(s, "2026-11-30 08:00:00"); r.State != "idle" || r.Last != nil {
		t.Fatalf("empty: %+v", r)
	}

	// Your radio keyed up on RF: the hotspot is receiving.
	apply(t, s, "M: 2026-11-30 08:00:00.000 DMR Slot 2, received RF voice header from N0CALL to TG 3100")
	if r := radioAt(s, "2026-11-30 08:00:02"); r.State != "rx" || r.Mode != "DMR" || len(r.Calls) != 1 {
		t.Fatalf("rx: %+v", r)
	}
	apply(t, s, "M: 2026-11-30 08:00:03.000 DMR Slot 2, received RF end of voice transmission from N0CALL to TG 3100, 3.0 seconds, BER: 0.1%")

	// Within the 20 s hang: standby on DMR, counting from the end of the call.
	r := radioAt(s, "2026-11-30 08:00:10")
	if r.State != "standby" || r.Mode != "DMR" || r.Until.Format("15:04:05") != "08:00:23" || r.Last.Call != "N0CALL" {
		t.Fatalf("standby: %+v", r)
	}
	// After the hang: idle, with the last call still there to show dimmed.
	if r := radioAt(s, "2026-11-30 08:00:24"); r.State != "idle" || r.Last == nil || r.Last.Call != "N0CALL" {
		t.Fatalf("idle: %+v", r)
	}

	// Network traffic keys the hotspot's transmitter: TX, and TX wins over RX.
	apply(t, s,
		"M: 2026-11-30 08:01:00.000 DMR Slot 1, received RF voice header from N0CALL to TG 9",
		"M: 2026-11-30 08:01:00.500 DMR Slot 2, received network voice header from N1CALL to TG 3100",
	)
	r = radioAt(s, "2026-11-30 08:01:01")
	if r.State != "tx" || len(r.Calls) != 2 || !r.Calls[0].Net {
		t.Fatalf("tx first: %+v", r)
	}
	// While you are keyed, the last caller who was not you is N1CALL.
	if r.LastOther == nil || r.LastOther.Call != "N1CALL" {
		t.Fatalf("last other: %+v", r.LastOther)
	}

	// Modem closed: offline, whatever the calls say.
	apply(t, s, "M: 2026-11-30 08:01:02.000 Closing the MMDVM")
	if r := radioAt(s, "2026-11-30 08:01:03"); r.State != "offline" {
		t.Fatalf("offline: %+v", r)
	}
}
