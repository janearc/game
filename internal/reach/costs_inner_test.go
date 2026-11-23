package reach

import (
	"maps"
	"strings"
	"testing"
)

// costOf is what costs says of the lines printed, one to a line.
func costOf(lines ...string) map[string]float64 {
	return costs(strings.Join(lines, "\n") + "\n")
}

// only a test that ended with a pass or a fail is priced: a test that
// only began, or printed, or never ended, has no seconds, and neither
// has the package.
func TestOnlyATestThatEndedIsPriced(t *testing.T) {
	t.Parallel()
	got := costOf(
		`{"Action":"run","Test":"TestA"}`,
		`{"Action":"output","Test":"TestA","Output":"x"}`,
		`{"Action":"pass","Test":"TestA","Elapsed":1.5}`,
		`{"Action":"run","Test":"TestB"}`,
		`{"Action":"output","Test":"TestB","Output":"x"}`,
		`{"Action":"pass","Test":"TestA/sub","Elapsed":0.5}`,
		`{"Action":"pass","Package":"p","Elapsed":9}`,
		`{"Action":"fail","Package":"p","Elapsed":9}`,
		`{"Action":"fail","Test":"TestC","Elapsed":2}`,
		`{"Action":"skip","Test":"TestD","Elapsed":0}`,
	)
	want := map[string]float64{"TestA": 1.5, "TestC": 2}
	if !maps.Equal(got, want) {
		t.Errorf("costs %v, want %v", got, want)
	}
}

// anti: a test that ends is priced, with whatever came before it.
func TestAntiATestThatEndsIsPriced(t *testing.T) {
	t.Parallel()
	got := costOf(
		`{"Action":"run","Test":"TestB"}`,
		`{"Action":"pass","Test":"TestB","Elapsed":3}`,
	)
	if !maps.Equal(got, map[string]float64{"TestB": 3}) {
		t.Errorf("costs %v", got)
	}
}

// a line that is not an event is skipped whole: one that is json but
// has a field of the wrong kind says nothing, and is not zero seconds.
func TestALineThatIsNotAnEventIsSkipped(t *testing.T) {
	t.Parallel()
	got := costOf(
		`{"Action":"pass","Test":"TestA","Elapsed":"fast"}`,
		`ok example.com/m/a 0.3s`,
		`{"Action":"pass","Test":"TestB","Elapsed":3}`,
	)
	if !maps.Equal(got, map[string]float64{"TestB": 3}) {
		t.Errorf("costs %v", got)
	}
}

// a single line is read, with or without its line end: the buffer is
// the size of what was printed, so a line as long as all of it fits.
func TestAWholeOutputOfOneLineIsRead(t *testing.T) {
	t.Parallel()
	line := `{"Action":"pass","Test":"TestA","Elapsed":4}`
	for _, printed := range []string{line, line + "\n"} {
		if got := costs(printed); !maps.Equal(got,
			map[string]float64{"TestA": 4}) {
			t.Errorf("%q: costs %v", printed, got)
		}
	}
}

// a line longer than the scanner's own limit is read.
func TestALongLineIsRead(t *testing.T) {
	t.Parallel()
	long := `{"Action":"output","Test":"TestA","Output":"` +
		strings.Repeat("x", 1<<17) + `"}`
	got := costOf(long,
		`{"Action":"pass","Test":"TestA","Elapsed":4}`)
	if !maps.Equal(got, map[string]float64{"TestA": 4}) {
		t.Errorf("costs %v", got)
	}
}
