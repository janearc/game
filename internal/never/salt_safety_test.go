package never_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/never"
)

func TestBakeDoesNotFollowOutputSymlinks(t *testing.T) {
	for _, mode := range []string{"hashes", "directory", "internal hashes"} {
		t.Run(mode, func(t *testing.T) {
			here := setup(t, "made-up-word\n")
			outside := t.TempDir()
			victim := filepath.Join(outside, "hashes")
			write(t, victim, "keep me")
			if mode == "internal hashes" {
				victim = filepath.Join(here.game, "inside-victim")
				write(t, victim, "keep me")
			}
			link := filepath.Join(here.hashesDir(), "hashes")
			destination := victim
			if mode == "directory" {
				link = here.hashesDir()
				destination = outside
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(destination, link); err != nil {
				t.Fatal(err)
			}
			if _, err := here.bake(); err == nil {
				t.Fatal("bake accepted an output outside the game directory")
			}
			body, err := os.ReadFile(victim)
			if err != nil || string(body) != "keep me" {
				t.Fatalf("outside file changed: %q, %v", body, err)
			}
		})
	}
}

func TestBakePreservesAndProtectsExistingSalt(t *testing.T) {
	here := setup(t, "made-up-word\n")
	write(t, here.salt(), " kept salt \n")
	if err := os.Chmod(here.salt(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := here.bake(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(here.salt())
	if err != nil || string(body) != " kept salt \n" {
		t.Fatalf("salt changed: %q, %v", body, err)
	}
	info, err := os.Stat(here.salt())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("salt mode: %v, %v", info, err)
	}
}

func TestBakeRefusesEmptyOrSymlinkSalt(t *testing.T) {
	for _, mode := range []string{"empty", "symlink outside", "symlink inside"} {
		t.Run(mode, func(t *testing.T) {
			here := setup(t, "made-up-word\n")
			victim := here.salt()
			if mode == "empty" {
				write(t, victim, "\n")
			} else {
				victim = filepath.Join(t.TempDir(), "unrelated")
				if mode == "symlink inside" {
					victim = filepath.Join(filepath.Dir(here.salt()), "unrelated")
				}
				write(t, victim, "untouched\n")
				if err := os.Chmod(victim, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(victim, here.salt()); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(victim)
			info, _ := os.Stat(victim)
			_, err := here.bake()
			if err == nil || (mode == "empty" &&
				!strings.Contains(err.Error(), "move it aside")) {
				t.Fatalf("expected an informative refusal: %v", err)
			}
			after, readErr := os.ReadFile(victim)
			afterInfo, statErr := os.Stat(victim)
			if readErr != nil || statErr != nil || string(after) != string(before) ||
				afterInfo.Mode().Perm() != info.Mode().Perm() {
				t.Fatal("salt or unrelated file was changed")
			}
		})
	}
}

func TestConcurrentFirstBakesShareOneSalt(t *testing.T) {
	base := setup(t, "made-up-word\n")
	const n = 8
	type result struct {
		body []byte
		err  error
	}
	results := make(chan result, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		game := t.TempDir()
		mkdir(t, filepath.Join(game, "internal", "sweep", "never"))
		go func() {
			<-start
			_, err := never.Bake(base.words, game)
			if err != nil {
				results <- result{err: err}
				return
			}
			path := filepath.Join(game, "internal", "sweep", "never", "hashes")
			body, err := os.ReadFile(path)
			results <- result{body: body, err: err}
		}()
	}
	close(start)
	var first string
	for i := 0; i < n; i++ {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if i == 0 {
			first = string(got.body)
		} else if string(got.body) != first {
			t.Fatal("concurrent builds used different salts")
		}
	}
}

func TestBakeDoesNotTruncateHardLinkedHashes(t *testing.T) {
	here := setup(t, "made-up-word\n")
	victim := filepath.Join(t.TempDir(), "victim")
	write(t, victim, "keep me")
	if err := os.Link(victim,
		filepath.Join(here.hashesDir(), "hashes")); err != nil {
		t.Skipf("hard links unsupported: %v", err)
	}
	if _, err := here.bake(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(victim)
	if err != nil || string(body) != "keep me" {
		t.Fatalf("hard-linked file changed: %q, %v", body, err)
	}
}

func TestBakeDoesNotChmodHardLinkedSalt(t *testing.T) {
	here := setup(t, "made-up-word\n")
	victim := filepath.Join(t.TempDir(), "victim")
	write(t, victim, "kept salt\n")
	if err := os.Chmod(victim, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, here.salt()); err != nil {
		t.Skipf("hard links unsupported: %v", err)
	}
	if _, err := here.bake(); err == nil {
		t.Fatal("accepted a shared salt requiring chmod")
	}
	info, err := os.Stat(victim)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("unrelated file permissions changed: %v %v", info, err)
	}
}
