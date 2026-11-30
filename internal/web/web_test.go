package web

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/mmdvm"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/state"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/sysinfo"
)

func TestStatusAndEvents(t *testing.T) {
	st := state.New(10)
	st.SetStation(state.Station{Callsign: "N0CALL"}, sysinfo.Static{})
	srv := &Server{State: st, MinGap: 10 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // deadline for every read below
	defer cancel()
	go srv.Broadcast(ctx)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Page and assets are served.
	for _, p := range []string{"/", "/app.js", "/style.css", "/icon.svg"} {
		res, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", p, res.StatusCode)
		}
		if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("%s: Cache-Control %q; an upgrade could leave stale files in browsers", p, cc)
		}
	}

	// JSON snapshot.
	res, err := http.Get(ts.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	var snap state.Snapshot
	if err := json.NewDecoder(res.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if snap.Station.Callsign != "N0CALL" {
		t.Fatalf("callsign %q", snap.Station.Callsign)
	}

	// Event stream: a snapshot on connect, then one after a change.
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/events", nil)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rd := bufio.NewReader(res.Body)
	next := func() state.Snapshot {
		t.Helper()
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if d, ok := strings.CutPrefix(line, "data: "); ok {
				var s state.Snapshot
				if err := json.Unmarshal([]byte(d), &s); err != nil {
					t.Fatal(err)
				}
				return s
			}
		}
	}
	if first := next(); len(first.Heard) != 0 {
		t.Fatalf("first snapshot has %d rows", len(first.Heard))
	}
	ev, ok := mmdvm.Parse("M: 2026-11-30 07:31:54.457 DMR Slot 2, received network voice header from N0CALL to TG 6")
	if !ok {
		t.Fatal("parse")
	}
	st.ApplyMMDVM(ev)
	for i := 0; i < 5; i++ { // the stream may first carry snapshots queued before the call
		if s := next(); len(s.Heard) == 1 && s.Heard[0].Active {
			return
		}
	}
	t.Fatal("no snapshot with the active call")
}
