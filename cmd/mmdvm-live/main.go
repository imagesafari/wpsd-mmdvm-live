// Command mmdvm-live serves a read-only live view of a WPSD / Pi-Star MMDVM
// hotspot. It follows the MMDVMHost and gateway logs and pushes changes to the
// browser; it never runs another program.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/gateway"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/ini"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/lookup"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/mmdvm"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/state"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/sysinfo"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/tail"
	"github.com/imagesafari/wpsd-mmdvm-live/internal/web"
)

// version is set at build time: -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	listen := flag.String("listen", ":8080", "HTTP listen address")
	cfgPath := flag.String("mmdvmhost", "/etc/mmdvmhost", "MMDVMHost config")
	logDir := flag.String("logdir", "", "log directory (default: [Log] FilePath from the MMDVMHost config)")
	ids := flag.String("dmrids", "/usr/local/etc/DMRIds.dat", "DMR ID file, for operator names")
	tgs := flag.String("tgnames", "/usr/local/etc/BM_TGs.json", "talkgroup name file")
	users := flag.String("usercsv", "/usr/local/etc/user.csv", "RadioID user file, for caller name and location")
	countries := flag.String("countries", "/usr/local/etc/countries.json", "callsign prefix file, for country flags")
	flagDir := flag.String("flagdir", "/var/www/dashboard/images/flags/250px", "folder of <iso>.png flag images (WPSD ships one)")
	dashGit := flag.String("wpsd-git", "/var/www/dashboard/.git", "WPSD dashboard git dir, for its version")
	wpsdURL := flag.String("wpsd-url", "/", "link to the WPSD dashboard; a path is taken on the same host, port 80")
	rows := flag.Int("rows", 50, "last-heard rows to keep")
	gwCfg := map[gateway.Source]*string{
		gateway.DMR: flag.String("dmrgateway", "/etc/dmrgateway", "DMRGateway config, for its log settings"),
		gateway.YSF: flag.String("ysfgateway", "/etc/ysfgateway", "YSFGateway config, for its log settings"),
		gateway.P25: flag.String("p25gateway", "/etc/p25gateway", "P25Gateway config, for its log settings"),
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("mmdvm-live", version)
		return
	}
	log.Printf("mmdvm-live %s", version)

	cfg, err := ini.Load(*cfgPath)
	if err != nil {
		log.Fatalf("mmdvm-live: %v", err)
	}
	dir := *logDir
	if dir == "" {
		dir = cfg.Get("Log", "FilePath", "/var/log/pi-star")
	}

	st := state.New(*rows)
	flags, err := lookup.LoadFlags(*countries)
	if err != nil {
		log.Printf("mmdvm-live: country flags unavailable: %v", err)
	}
	st.Callers = &lookup.Callers{UserCSV: *users, Names: &lookup.Names{Path: *ids}, Flags: flags}
	if t, err := lookup.LoadTGNames(*tgs); err != nil {
		log.Printf("mmdvm-live: talkgroup names unavailable: %v", err)
	} else {
		st.TGs = t
	}
	st.SetStation(station(cfg, *wpsdURL), sysinfo.ReadStatic(*dashGit))

	followers := []*tail.Follower{
		{Dir: dir, Root: cfg.Get("Log", "FileRoot", "MMDVM"), Undated: cfg.Get("Log", "FileRotate", "1") == "0",
			Line: func(l string) {
				if ev, ok := mmdvm.Parse(l); ok {
					st.ApplyMMDVM(ev)
				}
			}},
	}
	for _, src := range []gateway.Source{gateway.DMR, gateway.YSF, gateway.P25} {
		// A gateway's own [Log] section wins; WPSD uses the defaults.
		gdir, groot, undated := dir, string(src), false
		if gc, err := ini.Load(*gwCfg[src]); err == nil {
			gdir = gc.Get("Log", "FilePath", gdir)
			groot = gc.Get("Log", "FileRoot", groot)
			undated = gc.Get("Log", "FileRotate", "1") == "0"
		} else if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("mmdvm-live: %v", err)
		}
		followers = append(followers, &tail.Follower{Dir: gdir, Root: groot, Undated: undated, Line: func(l string) {
			if ev, ok := gateway.Parse(src, l); ok {
				st.ApplyGateway(src, ev)
			}
		}})
	}
	t0 := time.Now()
	for _, f := range followers {
		f.Backfill()
	}
	st.EnableLookups()
	log.Printf("mmdvm-live: read recent logs from %s in %v", dir, time.Since(t0).Round(time.Millisecond))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	for _, f := range followers {
		go f.Run(ctx)
	}

	// Host stats only while someone is watching.
	var watchers atomic.Int64
	srv := &web.Server{State: st, FlagDir: *flagDir, OnClient: func(n int) { watchers.Store(int64(n)) }}
	go watchConfig(ctx, *cfgPath, *wpsdURL, st)
	go srv.Broadcast(ctx)
	go func() {
		var smp sysinfo.Sampler
		st.SetSys(smp.Sample())
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if watchers.Load() > 0 {
					st.SetSys(smp.Sample())
				}
			}
		}
	}()

	hs := &http.Server{Addr: *listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Printf("mmdvm-live: listening on %s", *listen)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("mmdvm-live: %v", err)
		os.Exit(1)
	}
}

func station(cfg ini.File, wpsdURL string) state.Station {
	hz := func(k string) int64 {
		v, _ := strconv.ParseInt(cfg.Get("Info", k, "0"), 10, 64)
		return v
	}
	on := func(sec string) bool { return cfg.Get(sec, "Enable", "0") == "1" }
	return state.Station{
		Callsign: cfg.Get("General", "Callsign", ""),
		ID:       cfg.Get("General", "Id", ""),
		RXHz:     hz("RXFrequency"),
		TXHz:     hz("TXFrequency"),
		Duplex:   cfg.Get("General", "Duplex", "0") == "1",
		Modes: map[string]bool{
			"D-Star": on("D-Star"), "DMR": on("DMR"), "YSF": on("System Fusion"),
			"P25": on("P25"), "NXDN": on("NXDN"), "M17": on("M17"),
			"POCSAG": on("POCSAG"), "FM": on("FM"),
		},
		DStarMod: cfg.Get("D-Star", "Module", ""),
		WPSDURL:  wpsdURL,
		Hang:     state.HangFromConfig(cfg),
		Paused:   paused(cfg),
	}
}

// pausedDir is where WPSD leaves <mode>_paused markers.
var pausedDir = "/etc"

// paused reports the modes WPSD has paused: a marker file exists and the mode is
// disabled in the config (WPSD's isPaused()).
func paused(cfg ini.File) map[string]bool {
	sections := map[string]string{"D-Star": "D-Star", "DMR": "DMR", "YSF": "System Fusion",
		"P25": "P25", "NXDN": "NXDN", "M17": "M17", "POCSAG": "POCSAG"}
	out := map[string]bool{}
	for mode, sec := range sections {
		if _, err := os.Stat(filepath.Join(pausedDir, mode+"_paused")); err == nil && cfg.Get(sec, "Enable", "0") != "1" {
			out[mode] = true
		}
	}
	return out
}

// watchConfig re-reads the MMDVMHost config when WPSD changes it (or a mode is
// paused or resumed), so modes, frequencies and hang times stay current.
func watchConfig(ctx context.Context, path, wpsdURL string, st *state.State) {
	var lastMod time.Time
	var lastPaused map[string]bool
	if fi, err := os.Stat(path); err == nil {
		lastMod = fi.ModTime()
	}
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		fi, err := os.Stat(path)
		if err != nil {
			log.Printf("mmdvm-live: %v", err)
			continue
		}
		cfg, err := ini.Load(path)
		if err != nil {
			log.Printf("mmdvm-live: %v", err)
			continue
		}
		p := paused(cfg)
		if fi.ModTime().Equal(lastMod) && reflect.DeepEqual(p, lastPaused) {
			continue
		}
		if !fi.ModTime().Equal(lastMod) {
			log.Printf("mmdvm-live: %s changed; reloaded", path)
		}
		lastMod, lastPaused = fi.ModTime(), p
		st.UpdateStation(station(cfg, wpsdURL))
	}
}
