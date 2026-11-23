package contain_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/contain"
)

// withoutGo is the caller's environment with these names taken out, and
// the pairs given put in.
func withoutGo(drop []string, set ...string) []string {
	var env []string
	for _, each := range os.Environ() {
		name, _, _ := strings.Cut(each, "=")
		keep := true
		for _, gone := range drop {
			keep = keep && name != gone
		}
		if keep {
			env = append(env, each)
		}
	}
	return append(env, set...)
}

// the caller's go is asked, so a variable the caller set is the answer.
func TestLocateTakesWhatTheCallerSet(t *testing.T) {
	env := withoutGo([]string{"GOMODCACHE", "GOPATH"},
		"GOMODCACHE=/set/mod", "GOPATH=/set/path")
	got, err := contain.Locate(env)
	if err != nil {
		t.Fatal(err)
	}
	if mod, path := pathsOf(t, got); mod != "/set/mod" || path != "/set/path" {
		t.Errorf("located %q, %q from variables the caller set", mod, path)
	}
}

// pathsOf is the module cache and go path a world made from the located
// paths gives its workers.
func pathsOf(t *testing.T, got *contain.Go) (mod, path string) {
	t.Helper()
	made, err := contain.Make(contain.Disk(), t.TempDir(), nil, got)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(removing{world: made}.remove)
	env := made.Env(made.Tmp())
	mod, _ = valueOf(env, "GOMODCACHE")
	path, _ = valueOf(env, "GOPATH")
	return mod, path
}

// a variable the caller left unset has a default, and that is the answer:
// the module cache is under the go path, which is under the home folder.
func TestLocateTakesTheDefaultsOfAnUnsetCaller(t *testing.T) {
	home := quietHome(t)
	env := withoutGo([]string{"GOMODCACHE", "GOPATH", "GOENV"}, "HOME="+home)
	got, err := contain.Locate(env)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "go")
	mod := filepath.Join(want, "pkg", "mod")
	gotMod, gotPath := pathsOf(t, got)
	if gotPath != want || gotMod != mod {
		t.Errorf("located %q, %q, want the defaults under %s", gotMod,
			gotPath, want)
	}
}

// quietHome is a home of the test's own with go's telemetry off. In a
// home with no telemetry mode go starts a helper that writes there after
// go itself is done, and can write while the test removes the home.
func quietHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, under := range [][]string{
		{"Library", "Application Support", "go", "telemetry"},
		{".config", "go", "telemetry"},
	} {
		folder := filepath.Join(append([]string{home}, under...)...)
		if err := os.MkdirAll(folder, openMode); err != nil {
			t.Fatal(err)
		}
		mode := filepath.Join(folder, "mode")
		if err := os.WriteFile(mode, []byte("off"), fileMode); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// the anti-test of the two above: the answer follows the caller's
// variables, so the two cases give different answers.
func TestAntiLocateFollowsTheCaller(t *testing.T) {
	one, err := contain.Locate(withoutGo([]string{"GOMODCACHE", "GOPATH"},
		"GOMODCACHE=/one", "GOPATH=/one"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := contain.Locate(withoutGo([]string{"GOMODCACHE", "GOPATH"},
		"GOMODCACHE=/other", "GOPATH=/other"))
	if err != nil {
		t.Fatal(err)
	}
	oneMod, onePath := pathsOf(t, one)
	otherMod, otherPath := pathsOf(t, other)
	if onePath == otherPath || oneMod == otherMod {
		t.Errorf("two callers, one answer: %q, %q", oneMod, onePath)
	}
}

// goThatPrints puts a go on PATH that runs the script given.
func goThatPrints(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	body := "#!/bin/sh\n" + script + "\n"
	path := filepath.Join(bin, "go")
	if err := os.WriteFile(path, []byte(body), openMode); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// a go that fails, or that says anything but the nine lines asked for,
// is an error and not a guess.
func TestLocateRefusesWhatItCannotRead(t *testing.T) {
	for name, script := range map[string]string{
		"a go that fails":     "exit 1",
		"one line":            "echo /only",
		"two lines":           "echo /mod; echo /path",
		"eight lines":         "echo /mod; echo /path; echo; echo; echo; echo; echo; echo",
		"ten lines":           nineLines + "; echo /tenth",
		"no module cache":     "echo; echo /path; echo; echo; echo; echo; echo; echo; echo",
		"nothing at all":      "true",
		"a go that prints it": nineLines + "; exit 1",
	} {
		goThatPrints(t, script)
		got, err := contain.Locate(os.Environ())
		if err == nil {
			t.Errorf("%s: located %+v", name, got)
		}
	}
}

// nineLines is what a go prints for the nine names Locate asks: the two
// paths, a proxy and a checksum database set, four settings unset, and
// the toolchain.
const nineLines = "echo /mod; echo /path; echo file:///proxy; echo off; " +
	"echo; echo; echo; echo; echo go1.27.0+auto"

// a go that gives the nine lines is read as they are, and a setting with
// no value is left out of the world.
func TestLocateReadsTheNineLines(t *testing.T) {
	goThatPrints(t, nineLines)
	got, err := contain.Locate(os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if mod, path := pathsOf(t, got); mod != "/mod" || path != "/path" {
		t.Errorf("located %q, %q", mod, path)
	}
	env := envOf(t, got)
	proxy, _ := valueOf(env, "GOPROXY")
	sums, _ := valueOf(env, "GOSUMDB")
	if proxy != "file:///proxy" || sums != "off" {
		t.Errorf("the world fetches from %q, checking with %q", proxy, sums)
	}
	if toolchain, _ := valueOf(env, "GOTOOLCHAIN"); toolchain != "go1.27.0+auto" {
		t.Errorf("the world runs the toolchain %q", toolchain)
	}
	for _, unset := range []string{"GOPRIVATE", "GONOSUMDB", "GONOPROXY",
		"GOINSECURE"} {
		if value, found := valueOf(env, unset); found {
			t.Errorf("%s is %q, from a go that had none", unset, value)
		}
	}
}

// envOf is the environment a world made from the located answers gives
// its workers.
func envOf(t *testing.T, got *contain.Go) []string {
	t.Helper()
	made, err := contain.Make(contain.Disk(), t.TempDir(), nil, got)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(removing{world: made}.remove)
	return made.Env(made.Tmp())
}

// a proxy the caller set reaches the world, as the caller's go reports
// it, and one set otherwise reaches it otherwise.
func TestLocateTakesTheCallersProxy(t *testing.T) {
	for _, proxy := range []string{"file:///one", "file:///other"} {
		env := withoutGo([]string{"GOPROXY", "GOENV"}, "GOENV=off",
			"GOPROXY="+proxy)
		got, err := contain.Locate(env)
		if err != nil {
			t.Fatal(err)
		}
		if value, _ := valueOf(envOf(t, got), "GOPROXY"); value != proxy {
			t.Errorf("the caller's proxy %q reached the world as %q",
				proxy, value)
		}
	}
}

// the caller's choice of go reaches the world as the caller's go reports
// it, and another choice reaches it as that one. Neither asks for a go
// that is not already here.
func TestLocateTakesTheCallersToolchain(t *testing.T) {
	for _, toolchain := range []string{"local", "path"} {
		env := withoutGo([]string{"GOTOOLCHAIN", "GOENV"}, "GOENV=off",
			"GOTOOLCHAIN="+toolchain)
		got, err := contain.Locate(env)
		if err != nil {
			t.Fatal(err)
		}
		value, _ := valueOf(envOf(t, got), "GOTOOLCHAIN")
		if value != toolchain {
			t.Errorf("the caller's toolchain %q reached the world as %q",
				toolchain, value)
		}
	}
}

// a repository made in the world starts on main though the system's git
// settings, where a mac says main, are hidden from it.
func TestARepositoryMadeInTheWorldStartsOnMain(t *testing.T) {
	world := worldFor(t, []string{"PATH=" + os.Getenv("PATH")})
	repo := filepath.Join(world.Tmp(), "repo")
	initGit := exec.Command("git", "init", "-q", repo)
	initGit.Env = world.Env(world.Tmp())
	if out, err := initGit.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	head := exec.Command("git", "-C", repo, "symbolic-ref", "HEAD")
	head.Env = world.Env(world.Tmp())
	out, err := head.Output()
	if err != nil || strings.TrimSpace(string(out)) != "refs/heads/main" {
		t.Errorf("a new repository's HEAD is %q (%v)", out, err)
	}
}
