package logline

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	l, ok := Parse("M: 2026-11-30 07:31:54.457 DMR Slot 2, received ...")
	if !ok || l.Level != 'M' || l.Msg != "DMR Slot 2, received ..." ||
		!l.Time.Equal(time.Date(2026, 11, 30, 7, 31, 54, 457e6, time.UTC)) {
		t.Fatalf("%+v %v", l, ok)
	}
	l, ok = Parse("E: 2026-11-30 15:35:09: Error returned from recv, err=104")
	if !ok || l.Level != 'E' || l.Msg != "Error returned from recv, err=104" {
		t.Fatalf("%+v %v", l, ok)
	}
	for _, bad := range []string{"", "garbage", "M: not a date at all, really not"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("parsed %q", bad)
		}
	}
}
