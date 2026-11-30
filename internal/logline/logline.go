// Package logline splits a G4KLX-style log line into level, time and message.
package logline

import (
	"strings"
	"time"
)

// Line is one parsed log line. Time is UTC, as written by the G4KLX tools.
type Line struct {
	Level byte // 'M', 'I', 'W', 'E', 'D', 'F'
	Time  time.Time
	Msg   string
}

// Parse accepts the two timestamp layouts the hotspot logs use:
//
//	M: 2026-11-30 07:31:54.457 message      (MMDVMHost, DMRGateway, YSFGateway, P25Gateway)
//	M: 2026-11-30 14:35:09: message         (ircDDBGateway)
func Parse(s string) (Line, bool) {
	s = strings.TrimRight(s, "\r\n")
	if len(s) < 23 || s[1] != ':' || s[2] != ' ' {
		return Line{}, false
	}
	rest := s[3:]
	// Millisecond layout.
	if len(rest) >= 24 && rest[19] == '.' && rest[23] == ' ' {
		t, err := time.Parse("2006-01-02 15:04:05.000", rest[:23])
		if err == nil {
			return Line{Level: s[0], Time: t, Msg: rest[24:]}, true
		}
	}
	// ircDDBGateway layout.
	if len(rest) >= 21 && rest[19] == ':' && rest[20] == ' ' {
		t, err := time.Parse("2006-01-02 15:04:05", rest[:19])
		if err == nil {
			return Line{Level: s[0], Time: t, Msg: rest[21:]}, true
		}
	}
	return Line{}, false
}
