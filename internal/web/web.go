// Package web serves the live page, a JSON snapshot and a Server-Sent Events stream.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/state"
)

//go:embed static
var static embed.FS

// Server pushes a fresh snapshot to every connected browser when the state changes.
type Server struct {
	State    *state.State
	FlagDir  string        // folder of <iso>.png flags; empty serves none
	MinGap   time.Duration // coalesce changes; default 250 ms
	OnClient func(n int)   // told the client count when it changes (for sampling); called with the server's lock held, so it must not block

	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	sub, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // embedded at build time; cannot fail at run time
	}
	mux := http.NewServeMux()
	files := http.FileServerFS(sub)
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The embedded files carry no date, so browsers get no validator: tell them
		// to check every time, or an upgrade can leave an old app.js in use.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("GET /flags/{file}", s.flag)
	return mux
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(s.State.Snapshot()); err != nil {
		log.Printf("web: status: %v", err)
	}
}

var flagFile = regexp.MustCompile(`^[a-z]{2,3}\.png$`)

// flag serves a country flag from WPSD's flag folder. Only <iso>.png names are
// accepted, so the path cannot leave the folder.
func (s *Server) flag(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if s.FlagDir == "" || !flagFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, filepath.Join(s.FlagDir, name))
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan []byte, 4)
	s.add(ch)
	defer s.remove(ch)

	first, err := json.Marshal(s.State.Snapshot())
	if err != nil {
		log.Printf("web: events: %v", err)
		return
	}
	if !send(w, fl, first) {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			if !send(w, fl, b) {
				return
			}
		case <-ping.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func send(w http.ResponseWriter, fl http.Flusher, b []byte) bool {
	if _, err := w.Write([]byte("data: ")); err != nil {
		return false
	}
	if _, err := w.Write(b); err != nil {
		return false
	}
	if _, err := w.Write([]byte("\n\n")); err != nil {
		return false
	}
	fl.Flush()
	return true
}

func (s *Server) add(ch chan []byte) {
	s.mu.Lock()
	if s.clients == nil {
		s.clients = map[chan []byte]struct{}{}
	}
	s.clients[ch] = struct{}{}
	s.notify()
	s.mu.Unlock()
}

// notify reports the client count. It runs under s.mu so counts arrive in order.
func (s *Server) notify() {
	if s.OnClient != nil {
		s.OnClient(len(s.clients))
	}
}

func (s *Server) remove(ch chan []byte) {
	s.mu.Lock()
	delete(s.clients, ch)
	s.notify()
	s.mu.Unlock()
}

// Broadcast runs until ctx ends, sending one snapshot per burst of changes.
// With no clients connected it does no work beyond draining the change signal.
func (s *Server) Broadcast(ctx context.Context) {
	gap := s.MinGap
	if gap <= 0 {
		gap = 250 * time.Millisecond
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.State.Changed():
		}
		s.mu.Lock()
		n := len(s.clients)
		s.mu.Unlock()
		if n > 0 {
			b, err := json.Marshal(s.State.Snapshot())
			if err != nil {
				log.Printf("web: broadcast: %v", err)
			} else {
				s.mu.Lock()
				for ch := range s.clients {
					select {
					case ch <- b:
					default: // slow client: it gets the next snapshot instead
					}
				}
				s.mu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(gap):
		}
	}
}
