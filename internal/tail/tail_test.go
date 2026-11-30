package tail

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func appendTo(t *testing.T, p, s string) {
	t.Helper()
	fh, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString(s); err != nil {
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFollowAcrossMidnight(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 30, 23, 59, 58, 0, time.UTC)
	var got []string
	f := &Follower{Dir: dir, Root: "MMDVM", Now: func() time.Time { return now }, Line: func(l string) { got = append(got, l) }}
	day1 := filepath.Join(dir, "MMDVM-2026-11-30.log")
	day0 := filepath.Join(dir, "MMDVM-2026-11-29.log")

	appendTo(t, day0, "y1\n")
	appendTo(t, day1, "a\nb")
	f.Backfill() // yesterday whole, today up to the partial line
	appendTo(t, day1, "c\nd\n")
	f.Poll()
	appendTo(t, day1, "e") // written just before midnight, no newline yet

	now = now.Add(5 * time.Second) // 2026-12-01
	appendTo(t, filepath.Join(dir, "MMDVM-2026-12-01.log"), "f\n")
	f.Poll()

	want := []string{"y1", "a", "bc", "d", "e", "f"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestTruncateStartsOver(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	var got []string
	f := &Follower{Dir: dir, Root: "X", Now: func() time.Time { return now }, Line: func(l string) { got = append(got, l) }}
	p := filepath.Join(dir, "X-2026-11-30.log")
	appendTo(t, p, "one\ntwo\n")
	f.Backfill()
	if err := os.WriteFile(p, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.Poll()
	want := []string{"one", "two", "new"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestUndated(t *testing.T) {
	dir := t.TempDir()
	var got []string
	f := &Follower{Dir: dir, Root: "MMDVM", Undated: true, Line: func(l string) { got = append(got, l) }}
	appendTo(t, filepath.Join(dir, "MMDVM.log"), "a\n")
	if !f.Backfill() {
		t.Fatal("Backfill found no file")
	}
	appendTo(t, filepath.Join(dir, "MMDVM.log"), "b\n")
	f.Poll()
	if want := []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

// A log that never appears must be reported, not waited on in silence.
func TestMissingIsReported(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	f := &Follower{Dir: t.TempDir(), Root: "MMDVM", Now: func() time.Time { return now }, Line: func(string) {}}
	if f.Backfill() {
		t.Fatal("Backfill claims a file")
	}
	if !strings.Contains(buf.String(), "no MMDVM log yet") {
		t.Fatalf("startup said nothing: %q", buf.String())
	}
	buf.Reset()
	now = now.Add(MissingAfter + time.Second)
	f.warned = false // the startup warning counts; test the later reminder too
	f.Poll()
	if !strings.Contains(buf.String(), "has not existed") {
		t.Fatalf("poll said nothing: %q", buf.String())
	}
}
