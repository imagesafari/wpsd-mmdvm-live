// Package gateway reads link state from the DMRGateway, YSFGateway and P25Gateway logs.
//
// Message formats come from g4klx/DMRGateway (DMRGateway.cpp), g4klx/YSFClients
// (YSFGateway.cpp) and g4klx/P25Clients (P25Gateway.cpp).
package gateway

import (
	"regexp"
	"strings"
	"time"

	"github.com/imagesafari/wpsd-mmdvm-live/internal/logline"
)

// Source names the gateway a log belongs to.
type Source string

const (
	DMR Source = "DMRGateway"
	YSF Source = "YSFGateway"
	P25 Source = "P25Gateway"
)

// Event is a change of one link. Name is the network or link the change is about
// ("BM_3102_United_States", "XLX", "YSF", "P25"); Target is what it is linked to,
// empty when unlinked.
type Event struct {
	Time   time.Time
	Name   string
	Up     bool
	Target string
}

var (
	reDMRLogin = regexp.MustCompile(`^(.+?), Logged into the master (?:via DTC protocol )?successfully$`)
	reDMROpen  = regexp.MustCompile(`^(.+?), Opening DMR Network$`)
	reDMRClose = regexp.MustCompile(`^(.+?), Closing DMR Network$`)
	// DMRNetwork.cpp logs these at W/E level when a master link drops.
	reDMRDown    = regexp.MustCompile(`^(.+?), (Connection to the master has timed out|Master is closing down|Login to the master (?:via DTC protocol )?has failed|Socket has failed|Could not lookup the address of the master)`)
	reXLXLink    = regexp.MustCompile(`^XLX, (?:Re-)?[Ll]inking to (?:startup )?reflector (XLX\S+ \S)`)
	reXLXUnlink  = regexp.MustCompile(`^XLX, (?:Unlinking from|Disconnecting from)`)
	reYSFLinked  = regexp.MustCompile(`^Linked to (.+)$`)
	reYSFDown    = regexp.MustCompile(`^(?:Disconnect|Disconnecting|Closing YSF network connection|Closing FCS network connection|Link has failed)`)
	reP25Linked  = regexp.MustCompile(`^(?:Statically linked to reflector|Switched to reflector) (\d+)`)
	reP25Unlink  = regexp.MustCompile(`^Unlink(?:ed|ing) from reflector`)
	reP25Closing = regexp.MustCompile(`exited on receipt of SIG|^Starting P25Gateway`)
	reStarting   = regexp.MustCompile(`Gateway-\S+ is starting$`)
)

// AllLinks is the Name of an event that clears every link of that gateway
// (the gateway restarted).
const AllLinks = "*"

// Parse returns the link change a gateway log line describes.
func Parse(src Source, raw string) (Event, bool) {
	l, ok := logline.Parse(raw)
	// Lost links are logged at W and E level, so those count too.
	if !ok || !strings.ContainsRune("MIWE", rune(l.Level)) {
		return Event{}, false
	}
	msg := strings.TrimRight(l.Msg, " ")
	ev := Event{Time: l.Time}
	if reStarting.MatchString(msg) {
		ev.Name = AllLinks
		return ev, true
	}
	switch src {
	case DMR:
		if m := reXLXLink.FindStringSubmatch(msg); m != nil {
			ev.Name, ev.Up, ev.Target = "XLX", true, m[1]
			return ev, true
		}
		if reXLXUnlink.MatchString(msg) {
			ev.Name = "XLX"
			return ev, true
		}
		if m := reDMRDown.FindStringSubmatch(msg); m != nil {
			ev.Name, ev.Target = m[1], downReason(m[2])
			return ev, true
		}
		if m := reDMRLogin.FindStringSubmatch(msg); m != nil {
			if m[1] == "XLX" {
				return Event{}, false // login alone is not a link; wait for "Linking to"
			}
			ev.Name, ev.Up, ev.Target = m[1], true, "logged in"
			return ev, true
		}
		if m := reDMROpen.FindStringSubmatch(msg); m != nil && m[1] != "XLX" {
			ev.Name, ev.Target = m[1], ""
			return ev, true
		}
		if m := reDMRClose.FindStringSubmatch(msg); m != nil {
			ev.Name = m[1]
			return ev, true
		}
	case YSF:
		if m := reYSFLinked.FindStringSubmatch(msg); m != nil {
			ev.Name, ev.Up, ev.Target = "YSF", true, strings.TrimSpace(m[1])
			return ev, true
		}
		if reYSFDown.MatchString(msg) {
			ev.Name = "YSF"
			return ev, true
		}
	case P25:
		if m := reP25Linked.FindStringSubmatch(msg); m != nil {
			ev.Name, ev.Up, ev.Target = "P25", true, "TG "+m[1]
			return ev, true
		}
		if reP25Unlink.MatchString(msg) || reP25Closing.MatchString(msg) {
			ev.Name = "P25"
			return ev, true
		}
	}
	return Event{}, false
}

func downReason(s string) string {
	switch {
	case strings.HasPrefix(s, "Login"):
		return "login failed"
	case strings.HasPrefix(s, "Master is closing"):
		return "master closed"
	case strings.HasPrefix(s, "Could not lookup"):
		return "address lookup failed"
	default:
		return "connection lost"
	}
}
