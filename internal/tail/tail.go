// Package tail follows the G4KLX tools' log files across the daily switch to a
// new file. With FileRotate=1 (the default, and what WPSD uses) the tools write
// <root>-YYYY-MM-DD.log, named by the UTC date; with FileRotate=0 they write
// <root>.log.
//
// It polls with stat instead of inotify: one stat per interval is cheap, needs no
// dependency, and behaves the same on the tmpfs WPSD mounts at /var/log. Files are
// streamed line by line, so a large log does not have to fit in memory.
package tail

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// MissingAfter is how long a log may be absent before the follower says so.
var MissingAfter = 10 * time.Minute

// Follower reads one log family.
type Follower struct {
	Dir      string
	Root     string // "MMDVM", "DMRGateway", ...
	Undated  bool   // FileRotate=0: a single <root>.log
	Interval time.Duration
	Now      func() time.Time // for tests; defaults to time.Now
	Line     func(string)     // called for each complete line, in order

	path         string
	ino          uint64
	off          int64
	partial      string
	missingSince time.Time
	warned       bool
}

// PathFor returns the log path for a day.
func (f *Follower) PathFor(t time.Time) string {
	if f.Undated {
		return filepath.Join(f.Dir, f.Root+".log")
	}
	return filepath.Join(f.Dir, f.Root+"-"+t.UTC().Format("2006-01-02")+".log")
}

func (f *Follower) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// Backfill reads yesterday's and today's files from the start, so the state
// knows recent calls and links when the service starts. It returns false, after
// logging why, when neither file exists.
func (f *Follower) Backfill() bool {
	now := f.now()
	found := false
	if !f.Undated {
		found = f.streamWhole(f.PathFor(now.AddDate(0, 0, -1)))
	}
	f.path = f.PathFor(now)
	f.ino, f.off, f.partial = 0, 0, ""
	if f.readFrom(f.path) {
		found = true
	}
	if !found {
		log.Printf("tail: no %s log yet at %s; waiting for it (check -logdir, and [Log] FilePath / FileRoot / FileRotate)", f.Root, f.path)
		f.missingSince, f.warned = now, true
	}
	return found
}

func (f *Follower) streamWhole(path string) bool {
	fh, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("tail: %v", err)
		}
		return false
	}
	defer fh.Close()
	rd := bufio.NewReaderSize(fh, 64<<10)
	for {
		line, err := rd.ReadString('\n')
		if line != "" {
			f.Line(strings.TrimRight(line, "\r\n"))
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				log.Printf("tail: %s: %v", path, err)
			}
			return true
		}
	}
}

// Run polls until ctx ends.
func (f *Follower) Run(ctx context.Context) {
	iv := f.Interval
	if iv <= 0 {
		iv = 500 * time.Millisecond
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.Poll()
		}
	}
}

// Poll reads whatever was appended since the last call.
func (f *Follower) Poll() {
	want := f.PathFor(f.now())
	if want != f.path {
		// New UTC day: finish the old file, then start the new one at 0.
		f.readFrom(f.path)
		f.flushPartial()
		f.path, f.ino, f.off = want, 0, 0
	}
	if f.readFrom(f.path) {
		f.missingSince, f.warned = time.Time{}, false
		return
	}
	now := f.now()
	if f.missingSince.IsZero() {
		f.missingSince = now
	}
	if !f.warned && now.Sub(f.missingSince) >= MissingAfter {
		log.Printf("tail: %s has not existed for %v; nothing from %s will show", f.path, MissingAfter, f.Root)
		f.warned = true
	}
}

// readFrom streams new bytes from path. It returns false when the file does not exist.
func (f *Follower) readFrom(path string) bool {
	if path == "" {
		return false
	}
	fh, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("tail: %v", err)
		}
		return false
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		log.Printf("tail: %v", err)
		return true
	}
	var ino uint64
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		ino = sys.Ino
	}
	if ino != f.ino || st.Size() < f.off {
		// Replaced or truncated: start over.
		f.ino, f.off, f.partial = ino, 0, ""
	}
	if st.Size() == f.off {
		return true
	}
	if _, err := fh.Seek(f.off, io.SeekStart); err != nil {
		log.Printf("tail: %v", err)
		return true
	}
	// Read only up to the size seen now; later appends are picked up next poll.
	rd := bufio.NewReaderSize(io.LimitReader(fh, st.Size()-f.off), 64<<10)
	for {
		chunk, err := rd.ReadString('\n')
		f.off += int64(len(chunk))
		if strings.HasSuffix(chunk, "\n") {
			f.Line(strings.TrimRight(f.partial+chunk, "\r\n"))
			f.partial = ""
		} else {
			f.partial += chunk
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				log.Printf("tail: %s: %v", path, err)
			}
			return true
		}
	}
}

func (f *Follower) flushPartial() {
	if f.partial != "" {
		f.Line(strings.TrimRight(f.partial, "\r\n"))
		f.partial = ""
	}
}
