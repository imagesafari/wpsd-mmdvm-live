package state

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/gateway"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/lookup"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/mmdvm"
)

func apply(t *testing.T, s *State, lines ...string) {
	t.Helper()
	for _, l := range lines {
		ev, ok := mmdvm.Parse(l)
		if !ok {
			t.Fatalf("not parsed: %q", l)
		}
		s.ApplyMMDVM(ev)
	}
}

func TestWatchdogEndsActiveCall(t *testing.T) {
	s := New(10)
	apply(t, s,
		"M: 2026-11-30 08:00:00.000 DMR Slot 2, received network voice header from N0CALL to TG 6",
		"M: 2026-11-30 08:00:03.200 DMR Slot 2, network watchdog has expired, 3.2 seconds, 4% packet loss, BER: 0.0%",
	)
	h := s.Snapshot().Heard
	if len(h) != 1 || h[0].Active || h[0].Reason != "watchdog" || h[0].Duration != 3.2 || h[0].Loss != 4 {
		t.Fatalf("%+v", h)
	}
}

func TestNewCallReplacesActiveOnChannel(t *testing.T) {
	s := New(10)
	apply(t, s,
		"M: 2026-11-30 08:00:00.000 DMR Slot 2, received network voice header from N0CALL to TG 6",
		"M: 2026-11-30 08:00:05.000 DMR Slot 2, received network voice header from N1CALL to TG 6",
	)
	h := s.Snapshot().Heard
	if len(h) != 2 || !h[0].Active || h[0].Call != "N1CALL" || h[1].Active {
		t.Fatalf("%+v", h)
	}
}

func TestModemCloseEndsCalls(t *testing.T) {
	s := New(10)
	apply(t, s,
		"M: 2026-11-30 08:00:00.000 YSF, received RF header from N0CALL     to DG-ID 0",
		"M: 2026-11-30 08:00:02.000 Closing the MMDVM",
	)
	snap := s.Snapshot()
	if snap.Modem.Open || snap.Heard[0].Active || snap.Heard[0].Reason != "modem" || snap.Heard[0].Duration != 2 {
		t.Fatalf("%+v %+v", snap.Modem, snap.Heard)
	}
}

func TestRowsAreCapped(t *testing.T) {
	s := New(2)
	apply(t, s,
		"M: 2026-11-30 08:00:00.000 P25, received RF voice transmission from N0CALL to TG 1",
		"M: 2026-11-30 08:00:01.000 YSF, received RF header from N1CALL     to DG-ID 0",
		"M: 2026-11-30 08:00:02.000 D-Star, received RF header from N2CALL  /     to CQCQCQ  ",
	)
	if h := s.Snapshot().Heard; len(h) != 2 || h[0].Call != "N2CALL" {
		t.Fatalf("%+v", h)
	}
}

func TestGatewayRestartClearsItsLinks(t *testing.T) {
	s := New(10)
	s.ApplyGateway(gateway.DMR, gateway.Event{Name: "XLX", Up: true, Target: "XLX950 E"})
	s.ApplyGateway(gateway.YSF, gateway.Event{Name: "YSF", Up: true, Target: "US-US Reddit"})
	s.ApplyGateway(gateway.DMR, gateway.Event{Name: gateway.AllLinks})
	l := s.Snapshot().Links
	if len(l) != 1 || l[0].Name != "YSF" {
		t.Fatalf("%+v", l)
	}
}

// Names are not looked up while backfilling; EnableLookups fills them for the
// rows kept, and later rows get them as they arrive.
func TestLookupsAfterBackfill(t *testing.T) {
	ids := filepath.Join(t.TempDir(), "DMRIds.dat")
	if err := os.WriteFile(ids, []byte("1000001\tN0CALL\tAlice\n1000002\tN1CALL\tBob\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(10)
	s.Callers = &lookup.Callers{Names: &lookup.Names{Path: ids}}
	apply(t, s, "M: 2026-11-30 08:00:00.000 YSF, received RF header from N0CALL     to DG-ID 0")
	if n := s.Snapshot().Heard[0].Name; n != "" {
		t.Fatalf("looked up during backfill: %q", n)
	}
	s.EnableLookups()
	if n := s.Snapshot().Heard[0].Name; n != "Alice" {
		t.Fatalf("after EnableLookups: %q", n)
	}
	apply(t, s, "M: 2026-11-30 08:00:05.000 P25, received RF voice transmission from N1CALL to TG 1")
	if n := s.Snapshot().Heard[0].Name; n != "Bob" {
		t.Fatalf("live row: %q", n)
	}
}

func TestModemUnknownUntilSeen(t *testing.T) {
	s := New(10)
	if s.Snapshot().Modem.Known {
		t.Fatal("known before any log line")
	}
	apply(t, s, "M: 2026-11-30 08:00:00.000 Opening the MMDVM")
	if m := s.Snapshot().Modem; !m.Known || !m.Open {
		t.Fatalf("%+v", m)
	}
}
