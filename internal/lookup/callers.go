package lookup

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
)

// Caller is what WPSD's live caller view shows about a station.
type Caller struct {
	Name     string `json:"name,omitempty"`
	City     string `json:"city,omitempty"`
	State    string `json:"state,omitempty"`
	Country  string `json:"country,omitempty"`
	Flag     string `json:"flag,omitempty"`     // ISO code, lower case ("us"), from the callsign prefix
	FlagName string `json:"flagName,omitempty"` // the country or entity that prefix belongs to
}

// Callers finds caller details the way WPSD does: the RadioID user file
// (/usr/local/etc/user.csv: id,CALL,first,last,city,state,country) first, the
// DMR ID file for the name when the user file has no entry, and the callsign
// prefix (countries.json) for the flag and, as a fallback, the country.
//
// The user file is about 17 MB, so it is scanned on demand and the answers are
// cached; a new callsign is rare.
type Callers struct {
	UserCSV string
	Names   *Names // DMRIds.dat fallback for the name
	Flags   *Flags
	Max     int // cache entries; default 512

	mu     sync.Mutex
	cache  map[string]Caller
	order  []string
	warned sync.Once
}

// warn reports a problem with the user file once, so a missing or unreadable
// file is visible in the journal instead of every caller silently lacking a city.
func (c *Callers) warn(err error) {
	c.warned.Do(func() { log.Printf("lookup: caller locations unavailable: %v", err) })
}

// Lookup returns what is known about a callsign.
func (c *Callers) Lookup(call string) Caller {
	call = strings.ToUpper(strings.TrimSpace(call))
	if c == nil || call == "" {
		return Caller{}
	}
	c.mu.Lock()
	if v, ok := c.cache[call]; ok {
		c.mu.Unlock()
		return v
	}
	c.mu.Unlock()

	info := c.scanUsers(call)
	if info.Name == "" && c.Names != nil {
		info.Name = c.Names.Name(call)
	}
	if c.Flags != nil {
		info.Flag, info.FlagName = c.Flags.Lookup(call)
		if info.Country == "" {
			info.Country = info.FlagName
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache == nil {
		c.cache = map[string]Caller{}
	}
	max := c.Max
	if max <= 0 {
		max = 512
	}
	if _, dup := c.cache[call]; !dup {
		if len(c.order) >= max {
			delete(c.cache, c.order[0])
			c.order = c.order[1:]
		}
		c.order = append(c.order, call)
	}
	c.cache[call] = info
	return info
}

func (c *Callers) scanUsers(call string) Caller {
	if c.UserCSV == "" {
		return Caller{}
	}
	fh, err := os.Open(c.UserCSV)
	if err != nil {
		c.warn(err)
		return Caller{}
	}
	defer fh.Close()
	needle := "," + call + ","
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, needle) {
			continue
		}
		f := strings.Split(line, ",")
		if len(f) < 7 || f[1] != call {
			continue
		}
		return Caller{Name: strings.TrimSpace(f[2]), City: strings.TrimSpace(f[4]),
			State: strings.TrimSpace(f[5]), Country: strings.TrimSpace(f[6])}
	}
	if err := sc.Err(); err != nil {
		c.warn(err)
	}
	return Caller{}
}

// Flags maps callsign prefixes to countries, built from WPSD's countries.json
// exactly as its xGeoLookup class does: each country's prefixes, then its
// sub-entities, in file order; the first entry to claim a prefix keeps it;
// "AA-AL" and "K-N" ranges are expanded.
type Flags struct {
	byPrefix map[string]int
	entries  []flagEntry
}

type flagEntry struct{ name, iso string }

type countryJSON struct {
	Name        string   `json:"country_name"`
	Code        string   `json:"country_code"`
	Prefixes    []string `json:"prefixes"`
	SubEntities []struct {
		Name     string   `json:"name"`
		Code     string   `json:"country_code"`
		Prefixes []string `json:"prefixes"`
	} `json:"sub_entities"`
}

// LoadFlags reads countries.json.
func LoadFlags(path string) (*Flags, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var data []countryJSON
	if err := json.Unmarshal(b, &data); err != nil {
		return nil, err
	}
	f := &Flags{byPrefix: map[string]int{}}
	for _, c := range data {
		idx := len(f.entries)
		f.entries = append(f.entries, flagEntry{c.Name, c.Code})
		for _, p := range c.Prefixes {
			f.add(p, idx)
		}
		for _, s := range c.SubEntities {
			code := s.Code
			if code == "" {
				code = c.Code
			}
			sidx := len(f.entries)
			f.entries = append(f.entries, flagEntry{s.Name, code})
			for _, p := range s.Prefixes {
				f.add(p, sidx)
			}
		}
	}
	return f, nil
}

func (f *Flags) claim(key string, idx int) {
	if _, ok := f.byPrefix[key]; !ok {
		f.byPrefix[key] = idx
	}
}

func (f *Flags) add(p string, idx int) {
	start, end, isRange := strings.Cut(p, "-")
	if !isRange {
		f.claim(p, idx)
		return
	}
	switch {
	case len(start) == 2 && len(end) == 2:
		for c1 := start[0]; c1 <= end[0]; c1++ {
			lo, hi := byte('A'), byte('Z')
			if c1 == start[0] {
				lo = start[1]
			}
			if c1 == end[0] {
				hi = end[1]
			}
			for c2 := lo; c2 <= hi; c2++ {
				f.claim(string([]byte{c1, c2}), idx)
			}
		}
	case len(start) == 1 && len(end) == 1:
		for c := start[0]; c <= end[0]; c++ {
			f.claim(string(c), idx)
		}
	}
}

// Lookup returns the lower-case ISO code and name for a callsign's prefix, or
// "", "" when no prefix matches (WPSD shows no flag then).
func (f *Flags) Lookup(call string) (iso, name string) {
	if f == nil {
		return "", ""
	}
	call = strings.ToUpper(strings.TrimSpace(call))
	for n := 6; n >= 1; n-- {
		if len(call) < n {
			continue
		}
		if idx, ok := f.byPrefix[call[:n]]; ok {
			e := f.entries[idx]
			return strings.ToLower(e.iso), e.name
		}
	}
	return "", ""
}
