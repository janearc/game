package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/modules"
)

// the go.mod files of the nested fixture, each module's path its own and
// none under another's, as the hardest case for naming files.
const (
	rootGoMod   = "module example.com/m\n\ngo 1.22\n"
	azazelGoMod = "module example.com/azazel\n\ngo 1.22\n"
	nativeGoMod = "module example.com/native\n\ngo 1.22\n"
)

// a block of each module's profile, a file of two statements run.
const (
	rootBlock   = "example.com/m/a/a.go:1.1,2.2 2 1\n"
	azazelBlock = "example.com/azazel/x.go:3.1,4.2 2 1\n"
	nativeBlock = "example.com/native/n.go:1.1,2.2 2 1\n"
	setMode     = "mode: set\n"
)

// the nested modules of the fixture, from its root.
const (
	azazelRel = "azazel"
	nativeRel = "ferruccio/native"
)

// fixtureFolder is the mode a stand-in go makes a profile's folder with,
// as sys/stat.h's bits: the owner reads, writes and enters it.
const fixtureFolder = 0o700

// nestedTree is a repository of a root module and two nested ones, one
// of them two folders down.
func nestedTree(t *testing.T) string {
	t.Helper()
	return tree(t, map[string]string{
		"go.mod":                  rootGoMod,
		"a/a.go":                  "package a\n",
		"azazel/go.mod":           azazelGoMod,
		"azazel/x.go":             "package azazel\n",
		"ferruccio/native/go.mod": nativeGoMod,
		"ferruccio/native/n.go":   "package native\n",
	})
}

// nestedProfiles is what go test writes in each module of nestedTree,
// by the module's directory.
func nestedProfiles(root string) map[string]string {
	return map[string]string{
		root:                           setMode + rootBlock,
		filepath.Join(root, azazelRel): setMode + azazelBlock,
		filepath.Join(root, nativeRel): setMode + nativeBlock,
	}
}

// moduleWriter stands in for go: it records each call, fails one made
// in a directory fails names, and writes the profile a go test is asked
// for as go would, relative to the call's directory unless whole, with
// what profiles has for that directory.
type moduleWriter struct {
	calls    *[]call
	profiles map[string]string
	fails    map[string]error
}

// run is the runner.
func (writer moduleWriter) run(dir, name string, args ...string) (string,
	error) {
	*writer.calls = append(*writer.calls, call{dir, name, args})
	if err := writer.fails[dir]; err != nil {
		return "", err
	}
	for _, arg := range args {
		file, found := strings.CutPrefix(arg, "-coverprofile=")
		if !found {
			continue
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, file)
		}
		err := os.MkdirAll(filepath.Dir(file), fixtureFolder)
		if err == nil {
			err = os.WriteFile(file, []byte(writer.profiles[dir]),
				profileMode)
		}
		if err != nil {
			return "", err
		}
	}
	return "", nil
}

// measuredRun runs testsFor measured over dir with writer, finding the
// modules, and gives the calls it made.
func measuredRun(t *testing.T, dir string, writer moduleWriter) ([]call,
	error) {
	t.Helper()
	var calls []call
	writer.calls = &calls
	err := testsFor(dir, blankConfig(), writer.run, &bytes.Buffer{},
		testRun{measured: true, heard: func(string) {}})
	return calls, err
}

// testedAt is the call of a plain go test in dir with a profile.
func testedAt(dir, profile string) call {
	return call{dir, "go",
		[]string{"test", "-coverprofile=" + profile, "./..."}}
}

// each module's tests run in its own directory, the root's with its
// profile named from the root as ever, a nested one's by its whole path
// under the root's bin/.cover, its directory in the name.
func TestEveryModuleIsTestedInItsOwnDirectory(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	calls, err := measuredRun(t, root,
		moduleWriter{profiles: nestedProfiles(root)})
	if err != nil {
		t.Fatal(err)
	}
	want := []call{
		testedAt(root, "bin/.cover/go-plain.out"),
		testedAt(filepath.Join(root, azazelRel),
			filepath.Join(root, "bin/.cover/go-azazel-plain.out")),
		testedAt(filepath.Join(root, nativeRel),
			filepath.Join(root, "bin/.cover/go-ferruccio-native-plain.out")),
	}
	if !slices.EqualFunc(calls, want, sameCall) {
		t.Errorf("calls:\n%v\nwant\n%v", calls, want)
	}
}

// anti-test: no profile is written under a module's own directory, and
// every nested module's is named by a whole path under the root.
func TestAntiNoProfileIsWrittenUnderAModule(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	calls, err := measuredRun(t, root,
		moduleWriter{profiles: nestedProfiles(root)})
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{azazelRel, nativeRel} {
		_, err := os.Stat(filepath.Join(root, rel, "bin"))
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s has a bin of its own: %v", rel, err)
		}
	}
	under := filepath.Join(root, goFolder) + string(filepath.Separator)
	for _, made := range calls[count.One:] {
		profile := strings.TrimPrefix(made.args[count.One], "-coverprofile=")
		if !filepath.IsAbs(profile) || !strings.HasPrefix(profile, under) {
			t.Errorf("a nested profile not under %s: %s", under, profile)
		}
	}
}

// the profiles of every module merge into the one at the root, under
// one mode line, the root's blocks first.
func TestTheProfilesOfEveryModuleMergeIntoOne(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	if _, err := measuredRun(t, root,
		moduleWriter{profiles: nestedProfiles(root)}); err != nil {
		t.Fatal(err)
	}
	merged, err := os.ReadFile(filepath.Join(root, goProfile))
	if err != nil {
		t.Fatal(err)
	}
	want := setMode + rootBlock + azazelBlock + nativeBlock
	if string(merged) != want {
		t.Errorf("merged:\n%s\nwant\n%s", merged, want)
	}
}

// a nested module measured in another mode than the root's is refused,
// since their counts do not add.
func TestModesThatDifferAcrossModulesAreRefused(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	profiles := nestedProfiles(root)
	profiles[filepath.Join(root, azazelRel)] = "mode: count\n" + azazelBlock
	_, err := measuredRun(t, root, moduleWriter{profiles: profiles})
	if !errors.Is(err, errProfile) || !strings.Contains(err.Error(),
		"modes differ") {
		t.Errorf("modes of two modules: %v", err)
	}
}

// a nested module whose tests fail fails the run though the root's pass,
// names the module, and the module after it is still tested.
func TestANestedFailureFailsTheRunWhileTheRootPasses(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	failing := errors.New("exit status 1")
	writer := moduleWriter{profiles: nestedProfiles(root),
		fails: map[string]error{filepath.Join(root, azazelRel): failing}}
	calls, err := measuredRun(t, root, writer)
	if !errors.Is(err, failing) || !strings.HasPrefix(err.Error(),
		"in "+azazelRel+": ") {
		t.Errorf("a nested failure: %v", err)
	}
	last := calls[len(calls)-count.One]
	if last.dir != filepath.Join(root, nativeRel) {
		t.Errorf("the module after the failure did not run: %v", calls)
	}
}

// anti-test: when the root and a nested module both fail, both failures
// are returned, not the first alone.
func TestAntiEveryModuleThatFailsIsReported(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	ofRoot, ofAzazel := errors.New("root failed"), errors.New("azazel failed")
	writer := moduleWriter{profiles: nestedProfiles(root),
		fails: map[string]error{root: ofRoot,
			filepath.Join(root, azazelRel): ofAzazel}}
	_, err := measuredRun(t, root, writer)
	if !errors.Is(err, ofRoot) || !errors.Is(err, ofAzazel) {
		t.Errorf("both failures: %v", err)
	}
}

// anti-test: a repository of one module makes the call it always made,
// and leaves the files it always left.
func TestAntiOneModuleIsTestedAsItAlwaysWas(t *testing.T) {
	t.Parallel()
	root := tree(t, map[string]string{"go.mod": rootGoMod,
		"a/a.go": "package a\n"})
	calls, err := measuredRun(t, root,
		moduleWriter{profiles: nestedProfiles(root)})
	if err != nil {
		t.Fatal(err)
	}
	want := []call{testedAt(root, "bin/.cover/go-plain.out")}
	if !slices.EqualFunc(calls, want, sameCall) {
		t.Errorf("calls:\n%v\nwant\n%v", calls, want)
	}
	entries, err := os.ReadDir(filepath.Join(root, goFolder))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"go-plain.out", "go.out"}) {
		t.Errorf("files: %v", names)
	}
}

// the run's own lister, as --stale and a fingerprint give it, is asked
// in each module's directory, in order, and each module runs what it
// listed there: every module's packages are keyed.
func TestTheRunsListerIsAskedInEveryModule(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	var asked []string
	listed := func(dir string, rapid bool, by runner) ([]string, []string,
		error) {
		asked = append(asked, dir)
		return []string{"pkg-of-" + filepath.Base(dir)}, nil, nil
	}
	var calls []call
	writer := moduleWriter{calls: &calls, profiles: nestedProfiles(root)}
	err := testsFor(root, blankConfig(), writer.run, &bytes.Buffer{},
		testRun{heard: func(string) {}, listed: listed})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{root, filepath.Join(root, azazelRel),
		filepath.Join(root, nativeRel)}
	if !slices.Equal(asked, want) {
		t.Errorf("the lister was asked at %v, want %v", asked, want)
	}
	nested := calls[count.One]
	if !slices.Equal(nested.args, []string{"test", "pkg-of-azazel"}) {
		t.Errorf("a nested module's run: %v", nested)
	}
}

// with rapid asked for, each module's packages are listed in its own
// directory.
func TestRapidPackagesAreListedInEachModule(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	var calls []call
	writer := moduleWriter{calls: &calls}
	err := testsFor(root, dotted(t, "rapid checks 2"), writer.run,
		&bytes.Buffer{}, testRun{heard: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, made := range calls {
		dirs = append(dirs, made.dir)
	}
	want := []string{root, filepath.Join(root, azazelRel),
		filepath.Join(root, nativeRel)}
	if !slices.Equal(dirs, want) {
		t.Errorf("listed at %v, want %v", dirs, want)
	}
}

// profilesAsked is each profile the calls asked go test for, from root.
func profilesAsked(root string, calls []call) []string {
	var asked []string
	for _, made := range calls {
		for _, arg := range made.args {
			file, found := strings.CutPrefix(arg, "-coverprofile=")
			if !found {
				continue
			}
			if !filepath.IsAbs(file) {
				file = filepath.Join(root, file)
			}
			asked = append(asked, file)
		}
	}
	return asked
}

// two nested modules whose directories once made one profile name, a-b
// and a/b, are both tested, and each keeps a profile of its own.
func TestModulesOfLikeDirectoriesKeepTheirOwnProfiles(t *testing.T) {
	t.Parallel()
	root := tree(t, map[string]string{"go.mod": rootGoMod,
		"a/a.go": "package a\n", "a-b/go.mod": azazelGoMod,
		"a-b/x.go": "package azazel\n", "a/b/go.mod": nativeGoMod,
		"a/b/n.go": "package native\n"})
	written := map[string]string{
		root:                       setMode + rootBlock,
		filepath.Join(root, "a-b"): setMode + azazelBlock,
		filepath.Join(root, "a/b"): setMode + nativeBlock,
	}
	calls, err := measuredRun(t, root, moduleWriter{profiles: written})
	asked := profilesAsked(root, calls)
	distinct := slices.Compact(slices.Sorted(slices.Values(asked)))
	if err != nil || len(distinct) != len(written) {
		t.Fatalf("a-b and a/b: %v, profiles %v", err, asked)
	}
	for _, file := range asked {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("profile not kept: %v", err)
		}
	}
}

// a module's directory is put in a file name so no two share one, and
// the names a directory of no dash had are kept.
func TestModuleSlugsAreDistinctAndKeepTheirNames(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{{"a-b", "a/b"}, {"a-/b", "a/-b"},
		{"a_b", "a-b"}, {"a_-b", "a/b"}} {
		if moduleSlug(pair[0]) == moduleSlug(pair[1]) {
			t.Errorf("%s and %s share %s", pair[0], pair[1],
				moduleSlug(pair[0]))
		}
	}
	if moduleSlug(nativeRel) != "ferruccio-native" ||
		moduleSlug(azazelRel) != azazelRel {
		t.Errorf("names changed: %s, %s", moduleSlug(nativeRel),
			moduleSlug(azazelRel))
	}
}

// nestedGate is a gate tree of nestedTree's modules and a nested file.
func nestedGate(t *testing.T, cfg []string, profile string) (string,
	error) {
	t.Helper()
	var out bytes.Buffer
	err := gatedBy(t, nestedTree(t), gamed(t, cfg...), profile, &out)
	return out.String(), err
}

// a nested file under the floor fails it, named from the repository
// root; allowed by that name, it passes and is found in the profile.
func TestCoverGateFloorsANestedFileByItsRepositoryPath(t *testing.T) {
	t.Parallel()
	profile := setMode + rootBlock +
		"example.com/azazel/x.go:3.1,4.2 2 0\n"
	said, err := nestedGate(t, []string{"cover 60"}, profile)
	if !errors.Is(err, errUnderFloor) ||
		!strings.Contains(said, "cover: azazel: 0.0% is under") ||
		!strings.Contains(said, "not run: azazel/x.go:3") {
		t.Errorf("a nested file under the floor: %v\n%s", err, said)
	}
	said, err = nestedGate(t, []string{"cover 60",
		"cover allow azazel/x.go needs a device"}, profile)
	if err != nil || strings.Contains(said, "no such file") ||
		!strings.Contains(said, "cover allow azazel/x.go: needs a device") {
		t.Errorf("a nested file allowed: %v\n%s", err, said)
	}
}

// a file the profile names that no module holds is an error, not left
// out.
func TestAFileOfNoModuleInTheProfileIsAnError(t *testing.T) {
	t.Parallel()
	profile := setMode + rootBlock + "elsewhere.org/q/y.go:1.1,2.2 1 1\n"
	_, err := nestedGate(t, []string{"cover 10"}, profile)
	if !errors.Is(err, errOutsideModules) ||
		!strings.Contains(err.Error(), "elsewhere.org/q/y.go") {
		t.Errorf("a file of no module: %v", err)
	}
	_, err = profileByModule([]modules.Module{{Rel: modules.Root,
		Path: "example.com/m"}}, profile)
	if !errors.Is(err, errOutsideModules) {
		t.Errorf("split for html: %v", err)
	}
}

// a root with no go.mod of its own and a nested module is measured: the
// nested module alone runs, and its file is floored by its path. a run
// that ran nothing writes its empty profile at the root, which the floor
// says measured nothing.
func TestARootOfNestedModulesOnlyIsMeasured(t *testing.T) {
	t.Parallel()
	root := tree(t, map[string]string{"azazel/go.mod": azazelGoMod,
		"azazel/x.go": "package azazel\n"})
	calls, err := measuredRun(t, root,
		moduleWriter{profiles: nestedProfiles(root)})
	if err != nil || len(calls) != count.One ||
		calls[count.First].dir != filepath.Join(root, azazelRel) {
		t.Fatalf("only the nested module: %v, %v", err, calls)
	}
	files, err := profileFiles(root)
	if err == nil {
		err = coverGate(root, gamed(t, "cover 50"), files, &bytes.Buffer{})
	}
	if err != nil {
		t.Fatalf("the nested file: %v", err)
	}
	if files[count.First].path != "azazel/x.go" {
		t.Errorf("the nested file is named %+v", files)
	}
	if err := emptyProfile(root); err != nil {
		t.Fatal(err)
	}
	files, err = profileFiles(root)
	if err == nil {
		err = coverGate(root, gamed(t, "cover 50"), files, &bytes.Buffer{})
	}
	if !errors.Is(err, errNothingMeasured) {
		t.Errorf("an empty profile at the root: %v", err)
	}
}

// each module has its own html report, made in its directory from its
// part of the merged profile; the root's is where it always was.
func TestEachModuleHasItsOwnHTMLReport(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	if _, err := measuredRun(t, root,
		moduleWriter{profiles: nestedProfiles(root)}); err != nil {
		t.Fatal(err)
	}
	stand := &tools{}
	var out bytes.Buffer
	if err := coverGoHTML(root, stand.run, &out); err != nil {
		t.Fatal(err)
	}
	at := func(rel, profile, report string) call {
		return call{filepath.Join(root, rel), "go", []string{"tool",
			"cover", "-html=" + filepath.Join(root, goFolder, profile),
			"-o", filepath.Join(root, goFolder, report)}}
	}
	want := []call{at(".", "html.out", "go.html"),
		at(azazelRel, "html-azazel.out", "go-azazel.html"),
		at(nativeRel, "html-ferruccio-native.out", "go-ferruccio-native.html")}
	if !slices.EqualFunc(stand.calls, want, sameCall) {
		t.Errorf("calls:\n%v\nwant\n%v", stand.calls, want)
	}
	part, err := os.ReadFile(filepath.Join(root, goFolder, "html.out"))
	if err != nil || string(part) != setMode+rootBlock {
		t.Errorf("the root's part: %v %q", err, part)
	}
}

// a sealed run of a repository with nested modules is taken by its
// entries, as every module's packages are keyed: every module runs, and
// each file is named from the root by the module that holds it. named
// under the root's path alone, azazel's and native's files would fail it.
func TestASealedRunWithNestedModulesNamesEveryModule(t *testing.T) {
	t.Parallel()
	root := nestedTree(t)
	found, err := modules.Find(root)
	if err != nil {
		t.Fatal(err)
	}
	var calls []call
	writer := moduleWriter{calls: &calls, profiles: nestedProfiles(root)}
	pending := &filing{dir: root, keyed: map[string]keys.Key{
		"example.com/m/a": {}, "example.com/azazel": {}}}
	seal := &sealing{}
	err = ranOrSealed(root, blankConfig(), writer.run, &bytes.Buffer{},
		&bytes.Buffer{}, testRun{measured: true, modules: found,
			heard: func(string) {}}, pending, seal)
	if err != nil || seal.taken == nil || len(calls) != len(found) {
		t.Fatalf("sealed with nested modules: %v, taken %v, calls %v",
			err, seal.taken, calls)
	}
	var dirs []string
	for _, cover := range seal.taken.Covers {
		dirs = append(dirs, cover.Dir)
	}
	slices.Sort(dirs)
	if want := []string{"a", azazelRel, nativeRel}; !slices.Equal(dirs,
		want) {
		t.Errorf("covered %v, want %v", dirs, want)
	}
}

// the size of a large merged profile and the time its split may take,
// defined here: slayer's is hundreds of thousands of lines, and a split
// that grew with the square of a part would take minutes.
const (
	largeLines   = 200_000         // defined here: lines of blocks
	linesPerFile = 100             // defined here: a file's blocks
	splitBound   = 2 * time.Second // defined here: loose, not to flake
)

// a merged profile of many lines across two modules splits in time,
// every line in its module's part.
func TestALargeProfileSplitsByModuleInTime(t *testing.T) {
	t.Parallel()
	found := []modules.Module{{Rel: modules.Root, Path: "example.com/m"},
		{Rel: azazelRel, Path: "example.com/azazel"}}
	var merged strings.Builder
	merged.WriteString(setMode)
	paths := []string{"example.com/m", "example.com/azazel"}
	for line := range largeLines {
		file := line / linesPerFile
		fmt.Fprintf(&merged, "%s/f%d.go:%d.1,%d.2 1 1\n",
			paths[file%len(paths)], file, line, line)
	}
	began := time.Now()
	parts, err := profileByModule(found, merged.String())
	took := time.Since(began)
	if err != nil || took > splitBound {
		t.Fatalf("split: %v in %v", err, took)
	}
	lines := strings.Count(parts[modules.Root], "\n") +
		strings.Count(parts[azazelRel], "\n")
	if lines != largeLines+len(paths) {
		t.Errorf("%d lines in the parts, want %d", lines,
			largeLines+len(paths))
	}
}
