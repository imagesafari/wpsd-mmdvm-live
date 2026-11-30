// Package ini reads the flat INI files the G4KLX tools use (/etc/mmdvmhost, ...).
package ini

import (
	"bufio"
	"os"
	"strings"
)

// File maps section → key → value. Keys keep their case; lookups are exact.
type File map[string]map[string]string

// Load reads path. A missing file is an error for the caller to report.
func Load(path string) (File, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	f := File{}
	sec := ""
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "", line[0] == '#', line[0] == ';':
		case line[0] == '[' && strings.HasSuffix(line, "]"):
			sec = line[1 : len(line)-1]
			if f[sec] == nil {
				f[sec] = map[string]string{}
			}
		default:
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			if f[sec] == nil {
				f[sec] = map[string]string{}
			}
			f[sec][strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return f, sc.Err()
}

// Get returns the value, or def when the section or key is absent.
func (f File) Get(section, key, def string) string {
	if v, ok := f[section][key]; ok {
		return v
	}
	return def
}
