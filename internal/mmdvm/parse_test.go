package mmdvm

import (
	"bufio"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

const ts = "M: 2026-11-30 07:31:54.457 "

func TestParseFormats(t *testing.T) {
	cases := []struct {
		line string
		want Event
	}{
		{"DMR Slot 2, received network voice header from N0CALL to TG 6",
			Event{Kind: KindStart, Mode: "DMR", Slot: 2, Net: true, Call: "N0CALL", Target: "TG 6"}},
		{"DMR Slot 1, received RF late entry from N0CALL to 3100",
			Event{Kind: KindStart, Mode: "DMR", Slot: 1, Late: true, Call: "N0CALL", Target: "3100"}},
		{"DMR Slot 2, received RF end of voice transmission from N0CALL to TG 98003, 1.1 seconds, BER: 0.6%, RSSI: -47/-45/-46 dBm",
			Event{Kind: KindEnd, Mode: "DMR", Slot: 2, Call: "N0CALL", Target: "TG 98003", Duration: 1.1, Loss: -1, BER: 0.6, RSSI: &RSSI{-47, -45, -46}}},
		{"DMR Slot 2, RF voice transmission lost from N0CALL to TG 6, 2.0 seconds, BER: 1.5%",
			Event{Kind: KindEnd, Mode: "DMR", Slot: 2, Call: "N0CALL", Target: "TG 6", Duration: 2, Loss: -1, BER: 1.5, Reason: "lost"}},
		{"DMR Slot 2, network watchdog has expired, 3.2 seconds, 4% packet loss, BER: 0.0%",
			Event{Kind: KindChannelEnd, Mode: "DMR", Slot: 2, Net: true, Duration: 3.2, Loss: 4, BER: 0, Reason: "watchdog"}},
		{"DMR Slot 2, RF user has timed out",
			Event{Kind: KindChannelEnd, Mode: "DMR", Slot: 2, Duration: -1, Loss: -1, BER: -1, Reason: "timeout"}},
		{"D-Star, received network header from N1CALL  /7100 to CQCQCQ   via REF030 C",
			Event{Kind: KindStart, Mode: "D-Star", Net: true, Call: "N1CALL", Suffix: "7100", Target: "CQCQCQ", Via: "REF030 C"}},
		{"D-Star, received RF end of transmission from N0CALL  /     to        E, 3.1 seconds, BER: 1.0%, RSSI: -47/-47/-47 dBm",
			Event{Kind: KindEnd, Mode: "D-Star", Call: "N0CALL", Target: "E", Duration: 3.1, Loss: -1, BER: 1, RSSI: &RSSI{-47, -47, -47}}},
		{"D-Star, transmission lost from N0CALL  /     to CQCQCQ  , 0.4 seconds, BER: 2.0%",
			Event{Kind: KindEnd, Mode: "D-Star", Call: "N0CALL", Target: "CQCQCQ", Duration: 0.4, Loss: -1, BER: 2, Reason: "lost"}},
		{"D-Star, network watchdog has expired, 1.0 seconds,  3% packet loss",
			Event{Kind: KindChannelEnd, Mode: "D-Star", Net: true, Duration: 1, Loss: 3, BER: -1, Reason: "watchdog"}},
		{"YSF, received network data from N2CALL     to DG-ID 0 at REFLECTOR ",
			Event{Kind: KindStart, Mode: "YSF", Net: true, Call: "N2CALL", Target: "DG-ID 0", Via: "REFLECTOR"}},
		{"YSF, received network end of transmission from N2CALL     to DG-ID 0 at US-REDDIT , 0.2 seconds, 0% packet loss",
			Event{Kind: KindEnd, Mode: "YSF", Net: true, Call: "N2CALL", Target: "DG-ID 0", Via: "US-REDDIT", Duration: 0.2, Loss: 0, BER: -1}},
		{"YSF, received RF end of transmission from N0CALL     to DG-ID 0, 0.4 seconds, RSSI: -50/-48/-49 dBm",
			Event{Kind: KindEnd, Mode: "YSF", Call: "N0CALL", Target: "DG-ID 0", Duration: 0.4, Loss: -1, BER: -1, RSSI: &RSSI{-50, -48, -49}}},
		{"P25, received RF voice transmission from N0CALL to TG 10400",
			Event{Kind: KindStart, Mode: "P25", Call: "N0CALL", Target: "TG 10400"}},
		{"P25, network end of transmission from 10999 to TG 10400, 4.1 seconds, 0% packet loss",
			Event{Kind: KindEnd, Mode: "P25", Net: true, Call: "10999", Target: "TG 10400", Duration: 4.1, Loss: 0, BER: -1}},
		{"NXDN, received RF end of transmission from N0CALL to TG 65000, 2.0 seconds, BER: 0.5%, RSSI: -60/-55/-58dBm",
			Event{Kind: KindEnd, Mode: "NXDN", Call: "N0CALL", Target: "TG 65000", Duration: 2, Loss: -1, BER: 0.5, RSSI: &RSSI{-60, -55, -58}}},
		{"NXDN, received network transmission from N0CALL to TG 65000",
			Event{Kind: KindStart, Mode: "NXDN", Net: true, Call: "N0CALL", Target: "TG 65000"}},
		{"M17, received network voice transmission from ??/N0CALL to ALL",
			Event{Kind: KindStart, Mode: "M17", Net: true, Call: "N0CALL", Target: "ALL"}},
	}
	for _, c := range cases {
		got, ok := Parse(ts + c.line)
		if !ok {
			t.Errorf("not parsed: %q", c.line)
			continue
		}
		w := c.want
		if w.Kind == KindStart {
			w.Duration, w.Loss, w.BER = -1, -1, -1
		}
		got.Time = w.Time
		if !same(got, w) {
			t.Errorf("%q\n got  %+v\n want %+v", c.line, got, w)
		}
	}
}

func same(a, b Event) bool {
	ra, rb := a.RSSI, b.RSSI
	a.RSSI, b.RSSI = nil, nil
	if a != b {
		return false
	}
	if (ra == nil) != (rb == nil) {
		return false
	}
	return ra == nil || *ra == *rb
}

func TestParseIgnores(t *testing.T) {
	for _, l := range []string{
		"D-Star, non repeater RF header received from N0CALL  ",
		"DMR Slot 2, received network data header from N0CALL to TG 6, 3 blocks",
		"DMR Slot 2, ended network data transmission",
		"DMR Slot 2, Embedded Talker Alias Header",
		"P25, received RF header",
		"DMR, Opening DMR Network",
		"D-Star, invalid access attempt from N0CALL  ",
	} {
		if ev, ok := Parse(ts + l); ok {
			t.Errorf("parsed %q as %+v", l, ev)
		}
	}
}

// Every MMDVMHost line in the real log that names a station must either parse or
// be one the skip rules drop on purpose.
func TestRealLogCoverage(t *testing.T) {
	fh, err := os.Open("../../testdata/MMDVM-2026-11-30.log")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	call := regexp.MustCompile(`^M: \S+ \S+ (D-Star|DMR Slot \d|YSF|P25|NXDN|M17), .*\bfrom\b`)
	sc := bufio.NewScanner(fh)
	n := 0
	for sc.Scan() {
		l := sc.Text()
		if !call.MatchString(l) {
			continue
		}
		n++
		if _, ok := Parse(l); !ok && !strings.Contains(l, "non repeater") {
			t.Errorf("unparsed call line: %s", l)
		}
	}
	if n < 50 {
		t.Fatalf("only %d call lines found; the fixture or the pattern is wrong", n)
	}
}

func TestModemAndLink(t *testing.T) {
	if ev, ok := Parse(ts + "Opening the MMDVM"); !ok || ev.Kind != KindModemOpen {
		t.Errorf("open: %+v %v", ev, ok)
	}
	ev, ok := Parse(`M: 2026-11-30 06:39:30.000 D-Star link status set to "Linked to REF030 C "`)
	if !ok || ev.Kind != KindDStarLink || ev.Text != "Linked to REF030 C" {
		t.Errorf("link: %+v %v", ev, ok)
	}
	ev, ok = Parse("I: 2026-11-30 05:11:21.472 MMDVM protocol version: 1, description: MMDVM_HS_Hat-v1.4.17 20190529")
	if !ok || ev.Kind != KindModemInfo || !strings.HasPrefix(ev.Text, "MMDVM_HS_Hat") {
		t.Errorf("info: %+v %v", ev, ok)
	}
}

// The page reads rssi.avg; a missing JSON tag rendered "SNaN".
func TestRSSIJSON(t *testing.T) {
	b, err := json.Marshal(RSSI{Min: -50, Max: -40, Avg: -46})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"min":-50,"max":-40,"avg":-46}` {
		t.Fatalf("%s", b)
	}
}
