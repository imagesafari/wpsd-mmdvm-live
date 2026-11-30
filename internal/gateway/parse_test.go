package gateway

import (
	"bufio"
	"os"
	"testing"
)

// final replays a real gateway log and returns the last state of each link.
func final(t *testing.T, src Source, path string) map[string]Event {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	m := map[string]Event{}
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		ev, ok := Parse(src, sc.Text())
		if !ok {
			continue
		}
		if ev.Name == AllLinks {
			m = map[string]Event{}
			continue
		}
		m[ev.Name] = ev
	}
	return m
}

func TestRealLogs(t *testing.T) {
	dmr := final(t, DMR, "../../testdata/DMRGateway-2026-11-30.log")
	if e := dmr["XLX"]; !e.Up || e.Target != "XLX950 E" {
		t.Errorf("XLX: %+v", e)
	}
	if e := dmr["BM_3102_United_States"]; !e.Up {
		t.Errorf("BM: %+v", e)
	}
	ysf := final(t, YSF, "../../testdata/YSFGateway-2026-11-30.log")
	if e := ysf["YSF"]; !e.Up || e.Target != "US-US Reddit" {
		t.Errorf("YSF: %+v", e)
	}
	p25 := final(t, P25, "../../testdata/P25Gateway-2026-11-30.log")
	if e := p25["P25"]; !e.Up || e.Target != "TG 10400" {
		t.Errorf("P25: %+v", e)
	}
}

func TestUnlinks(t *testing.T) {
	for _, c := range []struct {
		src  Source
		line string
	}{
		{DMR, "M: 2026-11-30 08:00:00.000 XLX, Unlinking from reflector XLX950 E due to RF inactivity timeout"},
		{YSF, "M: 2026-11-30 08:00:00.000 Disconnecting due to inactivity"},
		{P25, "M: 2026-11-30 08:00:00.000 Unlinking from reflector 10400 due to inactivity"},
	} {
		ev, ok := Parse(c.src, c.line)
		if !ok || ev.Up {
			t.Errorf("%s %q: %+v %v", c.src, c.line, ev, ok)
		}
	}
}

// Lost links are logged at W/E level (DMRNetwork.cpp, YSFGateway.cpp); the link
// must show down after a successful login.
func TestLostLinks(t *testing.T) {
	for _, c := range []struct {
		src       Source
		up, down  string
		name, why string
	}{
		{DMR, "M: 2026-11-30 08:00:00.000 BM_3102_United_States, Logged into the master successfully",
			"E: 2026-11-30 08:05:00.000 BM_3102_United_States, Connection to the master has timed out, retrying connection",
			"BM_3102_United_States", "connection lost"},
		{DMR, "M: 2026-11-30 08:00:00.000 BM_3102_United_States, Logged into the master successfully",
			"E: 2026-11-30 08:05:00.000 BM_3102_United_States, Master is closing down",
			"BM_3102_United_States", "master closed"},
		{DMR, "M: 2026-11-30 08:00:00.000 BM_3102_United_States, Logged into the master successfully",
			"W: 2026-11-30 08:05:00.000 BM_3102_United_States, Login to the master has failed, retrying login ...",
			"BM_3102_United_States", "login failed"},
		{YSF, "M: 2026-11-30 08:00:00.000 Linked to US-US Reddit    ",
			"W: 2026-11-30 08:05:00.000 Link has failed, polls lost",
			"YSF", ""},
	} {
		up, ok := Parse(c.src, c.up)
		if !ok || !up.Up {
			t.Fatalf("%q: %+v %v", c.up, up, ok)
		}
		down, ok := Parse(c.src, c.down)
		if !ok || down.Up || down.Name != c.name || down.Target != c.why {
			t.Errorf("%q: %+v %v", c.down, down, ok)
		}
	}
}
