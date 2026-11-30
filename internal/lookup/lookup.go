// Package lookup finds operator names and talkgroup names in WPSD's data files.
//
// DMRIds.dat is about 7 MB (300k lines). Loading it into a map would cost tens of
// MB on a 512 MB Pi, so names are found by scanning the file on demand, and the
// answers are cached. A new callsign is rare; a scan takes tens of milliseconds.
package lookup

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
)

// Names resolves callsign → first name from a tab-separated DMRIds.dat
// ("ID<TAB>CALL<TAB>NAME").
type Names struct {
	Path string
	Max  int // cache entries; default 512

	mu     sync.Mutex
	cache  map[string]string
	order  []string
	warned sync.Once
}

// Name returns the operator name for a callsign, or "" when unknown.
func (n *Names) Name(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	if call == "" || n == nil || n.Path == "" {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if v, ok := n.cache[call]; ok {
		return v
	}
	name := n.scan(call)
	if n.cache == nil {
		n.cache = map[string]string{}
	}
	max := n.Max
	if max <= 0 {
		max = 512
	}
	if len(n.order) >= max {
		delete(n.cache, n.order[0])
		n.order = n.order[1:]
	}
	n.cache[call] = name
	n.order = append(n.order, call)
	return name
}

func (n *Names) scan(call string) string {
	fh, err := os.Open(n.Path)
	if err != nil {
		n.warned.Do(func() { log.Printf("lookup: operator names unavailable: %v", err) })
		return ""
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	needle := "\t" + call + "\t"
	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, needle)
		if i < 0 {
			continue
		}
		rest := line[i+len(needle):]
		if j := strings.IndexByte(rest, '\t'); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}
	if err := sc.Err(); err != nil {
		n.warned.Do(func() { log.Printf("lookup: reading %s: %v", n.Path, err) })
	}
	return ""
}

// TGNames maps talkgroup number → name, from WPSD's BM_TGs.json ({"91": "World-wide"}).
type TGNames map[string]string

// LoadTGNames reads the file; a missing or bad file gives an empty map and the error.
func LoadTGNames(path string) (TGNames, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return TGNames{}, err
	}
	m := TGNames{}
	if err := json.Unmarshal(b, &m); err != nil {
		return TGNames{}, err
	}
	return m, nil
}

// Name returns the name for "TG 91" or "91", or "".
func (t TGNames) Name(target string) string {
	return t[strings.TrimPrefix(target, "TG ")]
}
