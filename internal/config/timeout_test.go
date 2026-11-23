package config_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// the limit the docs show, defined here.
const shownTimeout = 30 * time.Minute // defined here: timeout 30m

// a timeout line is read as the duration it says, in a .game and in the
// dotfile alike.
func TestTimeoutIsRead(t *testing.T) {
	for _, dotfile := range []bool{true, false} {
		cfg, err := parsed("author Ada\ntimeout 30m\n", dotfile)
		if err != nil {
			t.Fatalf("dotfile %v: %v", dotfile, err)
		}
		if got := cfg.Timeout(); got != shownTimeout {
			t.Errorf("dotfile %v: timeout is %v, want %v", dotfile, got,
				shownTimeout)
		}
	}
}

// the anti-test: with no line the timeout is zero, which is no flag.
func TestAntiTimeoutUnsaidIsZero(t *testing.T) {
	cfg, err := parsed("author Ada\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Timeout(); got != count.Nothing {
		t.Errorf("timeout is %v with no line, want 0", got)
	}
}

// the anti-test: a duration that does not parse, zero in any form, and a
// negative one are each refused by file, line and key, and say what a
// good one looks like.
func TestTimeoutRefusesWhatIsNotADurationAboveZero(t *testing.T) {
	for _, bad := range []string{"soon", "30", "0", "0s", "-5m", "1h-5m"} {
		cfg, err := parsed("author Ada\ntimeout "+bad+"\n", false)
		want := "the.file:2: timeout: "
		if err == nil || !strings.HasPrefix(err.Error(), want) ||
			!strings.Contains(err.Error(), "timeout 30m") {
			t.Errorf("timeout %s: %v, want it to start %q and show "+
				"timeout 30m", bad, err, want)
		}
		if cfg.Timeout() != count.Nothing {
			t.Errorf("timeout %s was kept: %v", bad, cfg.Timeout())
		}
	}
}

// the anti-test: the line takes exactly one word.
func TestTimeoutTakesExactlyOneWord(t *testing.T) {
	for _, bad := range []string{"timeout\n", "timeout 30m 1h\n"} {
		_, err := parsed(bad, false)
		want := "the.file:1: timeout: "
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: %v, want it to start %q", bad, err, want)
		}
	}
}

// a second timeout line is refused at the second line, as a second
// gomaxprocs line is, and the first is not what is kept.
func TestASecondTimeoutLineIsRefusedByLine(t *testing.T) {
	cfg, err := parsed("timeout 30m\ntimeout 1h\n", false)
	want := "the.file:2: timeout: "
	if err == nil || !strings.HasPrefix(err.Error(), want) ||
		!strings.Contains(err.Error(), "this key is on one line at most") {
		t.Fatalf("a second line: %v, want it to start %q and say one "+
			"line at most", err, want)
	}
	if got := cfg.Timeout(); got == time.Hour {
		t.Errorf("the refused second line was kept: %v", got)
	}
}

// a converted .game keeps its limit: the .game5 says it in project.game,
// and the two read to the same config, as the equivalence holds every
// setting to.
func TestConvertKeepsTheTimeout(t *testing.T) {
	repo, done := converted(t, t.TempDir(), "name x\ntimeout 30m\n")
	text, held := textOf(done, ".game5/project.game")
	if !held || !strings.Contains(text, "timeout 30m") {
		t.Errorf("project.game is %q, want the timeout line in it", text)
	}
	said, err := config.Compare(repo)
	if err != nil || said != nil {
		t.Errorf("the .game and its .game5 differ: %v, %v", said, err)
	}
	var cfg config.Config
	if err := config.FoldGame5(&cfg, repo, filepath.Join(repo, "none")); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Timeout(); got != shownTimeout {
		t.Errorf("the .game5 reads timeout %v, want %v", got, shownTimeout)
	}
}

// the anti-test: a .game5 whose timeout is bad is refused by its own
// file and line.
func TestAntiGame5RefusesABadTimeout(t *testing.T) {
	repo := fresh(t, t.TempDir())
	put(t, filepath.Join(repo, ".game5", "project.game"),
		"name x\ntimeout 0s\n")
	var cfg config.Config
	err := config.FoldGame5(&cfg, repo, filepath.Join(repo, "none"))
	if err == nil || !strings.Contains(err.Error(), "project.game:2: timeout: ") {
		t.Errorf("a bad timeout in .game5: %v", err)
	}
}
