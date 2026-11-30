package state

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/mmdvm"
)

// wpsdRow is one row of testdata/wpsd-lastheard.json, made by running WPSD's own
// getLastHeard() on the same log (tools/wpsd-golden/run.sh).
type wpsdRow struct {
	Time, Mode, Call, ID, Target, Source, Duration, Loss, BER string
}

func feed(t *testing.T, s *State, path string) {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		if ev, ok := mmdvm.Parse(sc.Text()); ok {
			s.ApplyMMDVM(ev)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
}

// asWPSD renders our row the way WPSD's table fields read.
func asWPSD(r Row) wpsdRow {
	src := "RF"
	if r.Net {
		src = "Net"
	}
	loss := "0%" // WPSD shows 0% for RF, which reports no loss
	if r.Loss >= 0 {
		loss = fmt.Sprintf("%d%%", r.Loss)
	}
	ber := "---"
	if r.BER >= 0 {
		ber = fmt.Sprintf("%.1f%%", r.BER)
	}
	dur := ""
	if !r.Active && r.Duration >= 0 {
		dur = fmt.Sprintf("%.1f", r.Duration)
	}
	return wpsdRow{
		Time: r.LastSeen.Format("2006-01-02 15:04:05"), Mode: r.Channel, Call: r.Call,
		ID: r.Suffix, Target: r.Target, Source: src, Duration: dur, Loss: loss, BER: ber,
	}
}

func TestLastHeardMatchesWPSD(t *testing.T) {
	b, err := os.ReadFile("../../testdata/wpsd-lastheard.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []wpsdRow
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("golden file has no rows")
	}
	for i := range want {
		want[i].Target = strings.Join(strings.Fields(want[i].Target), " ")
	}

	s := New(50)
	feed(t, s, "../../testdata/MMDVM-2026-11-30.log")
	got := s.Snapshot().Heard

	if len(got) != len(want) {
		for _, r := range got {
			t.Logf("got  %+v", asWPSD(r))
		}
		t.Fatalf("rows: got %d, WPSD has %d", len(got), len(want))
	}
	for i := range want {
		if g := asWPSD(got[i]); g != want[i] {
			t.Errorf("row %d:\n got  %+v\n wpsd %+v", i, g, want[i])
		}
	}
}
