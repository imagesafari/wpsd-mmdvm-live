package lookup

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Same shape as WPSD's /usr/local/etc/countries.json (invented subset).
const countries = `[
 {"country_name": "United States", "country_code": "US", "prefixes": ["AA-AL", "K", "N", "W"],
  "sub_entities": [{"name": "Mariana Islands", "country_code": "MP", "prefixes": ["KH0", "NH0"]}]},
 {"country_name": "Alaska", "country_code": "US", "prefixes": ["KL", "AL"]},
 {"country_name": "South Korea", "country_code": "KR", "prefixes": ["DS-DT", "HL"]},
 {"country_name": "England", "country_code": "GB", "prefixes": ["G", "M"]},
 {"country_name": "Germany", "country_code": "DE", "prefixes": ["DA-DR"]}
]`

func TestFlags(t *testing.T) {
	f, err := LoadFlags(write(t, "countries.json", countries))
	if err != nil {
		t.Fatal(err)
	}
	for call, want := range map[string]string{
		"N0CALL": "us United States",
		"KH0ABC": "mp Mariana Islands", // longer prefix wins
		"AL7XX":  "us United States",   // AA-AL claimed AL first; first entry keeps it
		"KL7XX":  "us Alaska",
		"HL5ABC": "kr South Korea",
		"DT0AB":  "kr South Korea",
		"DL1ABC": "de Germany", // DA-DR range
		"G4ABC":  "gb England",
		"9999":   " ", // no match
	} {
		iso, name := f.Lookup(call)
		if got := iso + " " + name; got != want {
			t.Errorf("%s: got %q want %q", call, got, want)
		}
	}
}

func TestCallers(t *testing.T) {
	users := write(t, "user.csv", "1000001,N0CALL,Alex,Smith,Springfield,Ohio,United States\n1000002,N1CALL,Sam,,Rivertown,,\n")
	ids := write(t, "DMRIds.dat", "1000003\tN2CALL\tLee\n")
	f, _ := LoadFlags(write(t, "countries.json", countries))
	c := &Callers{UserCSV: users, Names: &Names{Path: ids}, Flags: f}

	got := c.Lookup("n0call")
	if got.Name != "Alex" || got.City != "Springfield" || got.State != "Ohio" || got.Country != "United States" || got.Flag != "us" {
		t.Errorf("N0CALL: %+v", got)
	}
	// No country in the user file: the prefix supplies it, as on WPSD.
	if got := c.Lookup("N1CALL"); got.Name != "Sam" || got.Country != "United States" {
		t.Errorf("N1CALL: %+v", got)
	}
	// Not in the user file: name from DMRIds.dat.
	if got := c.Lookup("N2CALL"); got.Name != "Lee" || got.City != "" {
		t.Errorf("N2CALL: %+v", got)
	}
	// A callsign inside another's line must not match ("N0CALLX" is not "N0CALL").
	if got := c.Lookup("N0CAL"); got.Name != "" {
		t.Errorf("partial match: %+v", got)
	}
}

// A missing user file is logged once, not silently ignored.
func TestMissingUserFileIsReported(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	c := &Callers{UserCSV: filepath.Join(t.TempDir(), "nope.csv")}
	c.Lookup("N0CALL")
	c.Lookup("N1CALL")
	if n := strings.Count(buf.String(), "caller locations unavailable"); n != 1 {
		t.Fatalf("logged %d times: %q", n, buf.String())
	}
}

// A line longer than bufio's 64 KiB default must not end the scan early.
func TestLongLineDoesNotStopScan(t *testing.T) {
	users := write(t, "user.csv", "1,X0X,"+strings.Repeat("a", 100<<10)+",,,,\n1000001,N0CALL,Alex,,Springfield,Ohio,United States\n")
	if got := (&Callers{UserCSV: users}).Lookup("N0CALL"); got.City != "Springfield" {
		t.Fatalf("%+v", got)
	}
}
