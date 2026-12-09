package main

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/repo"
)

// moduleTree is a Go module of one package with one test, committed, as
// the real go test runs it. the test passes unless failing says it fails.
func moduleTree(t *testing.T, failing bool) string {
	t.Helper()
	assertion := "\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n"
	if failing {
		assertion = "\tt.Fatal(\"fails\")\n"
	}
	dir := filepath.Join(t.TempDir(), "fp")
	gitTree(t, dir, map[string]string{
		".gitignore": "bin/\n",
		"go.mod":     "module example.test/fp\n\ngo " + goLine() + "\n",
		"one.go":     "package fp\n\n// One is one.\nfunc One() int { return 1 }\n",
		"one_test.go": "package fp\n\nimport \"testing\"\n\n" +
			"func TestOne(t *testing.T) {\n" + assertion + "}\n",
	})
	return dir
}

// goTests are the go test calls a fake runner kept.
func goTests(calls []string) []string {
	var tests []string
	for _, call := range calls {
		if strings.HasPrefix(call, "go test ") {
			tests = append(tests, call)
		}
	}
	return tests
}

// fingerprintFake is a go that passes a package of the module and writes
// its profile, saying what a go test says.
func fingerprintFake() *goFake {
	return &goFake{
		profiles: map[string]string{"./...": "mode: set\n" +
			"example.com/m/a/x.go:3.1,4.2 2 1\n"},
		says: map[string]string{"./...": "ok  \texample.com/m/a\t0.1s\t" +
			"coverage: 100.0% of statements\n"},
	}
}

// the release and game check --cover give go test the same words, so go
// keeps one result for both: the test arguments are the same list.
func TestReleaseAndCheckCoverBuildTheSameGoTestWords(t *testing.T) {
	t.Parallel()
	files := map[string]string{"go.mod": goMod, "a/x.go": "package a\n"}
	for _, fresh := range []bool{false, true} {
		call, err := parsedCall("check", []string{"--cover"})
		if err != nil {
			t.Fatal(err)
		}
		ask := coverWanted(call)
		ask.fresh = fresh
		checked, released := fingerprintFake(), fingerprintFake()
		err = checkWith(cleaned(t, "check", files), blankConfig(),
			checked.run, &bytes.Buffer{}, ask)
		if err != nil {
			t.Fatal(err)
		}
		err = releaseChecks(cleaned(t, "release", files), blankConfig(),
			releaseCheckAsk{fresh: fresh}, released.run, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		one, other := goTests(checked.calls), goTests(released.calls)
		if len(one) != 1 || !slices.Equal(one, other) ||
			!strings.Contains(one[0], "-coverprofile=") {
			t.Errorf("fresh %t: check %q, release %q", fresh, one, other)
		}
	}
}

// the anti-test: a check with no cover asked for stays as it was, with
// no profile; it is the release that runs measured.
func TestAntiPlainCheckStillRunsNoProfile(t *testing.T) {
	t.Parallel()
	fake := fingerprintFake()
	work := cleaned(t, "plain", map[string]string{"go.mod": goMod,
		"a/x.go": "package a\n"})
	if err := check(work, blankConfig(), fake.run, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if tests := goTests(fake.calls); len(tests) != 1 ||
		strings.Contains(tests[0], "-coverprofile") {
		t.Fatalf("a plain check ran %q", tests)
	}
}

// the release hears what each go test said, as it needs to take the
// fingerprint, and the check's own filing hears it too.
func TestReleaseChecksTellWhatGoTestSaid(t *testing.T) {
	t.Parallel()
	seal := &sealing{}
	work := cleaned(t, "heard", map[string]string{"go.mod": goMod,
		"a/x.go": "package a\n"})
	ask := releaseCheckAsk{seal: seal}
	err := releaseChecks(work, blankConfig(), ask,
		fingerprintFake().run, &bytes.Buffer{})
	heard := seal.heard
	if err != nil || len(heard) != 1 ||
		!strings.HasPrefix(heard[0], "ok  \texample.com/m/a\t") {
		t.Fatalf("heard %q, err %v", heard, err)
	}
}

// release still refuses on a failing test, and files no fingerprint.
func TestReleaseRefusesAFailingTestAndFilesNothing(t *testing.T) {
	t.Parallel()
	dir := moduleTree(t, true)
	here := repoAt(dir)
	source, err := releaseSource(here)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_, err = checkedAndFiled(here, blankConfig(), "v1", source,
		releaseCheckAsk{}, &out)
	if err == nil || !strings.Contains(out.String(), "fails") {
		t.Fatalf("a failing test was passed: %v\n%s", err, &out)
	}
	if _, err := os.Stat(filepath.Join(dir, fingerprint.Folder)); err == nil {
		t.Fatal("a fingerprint was filed for a failing tree")
	}
}

// a release that passes takes its fingerprint for the tag, to carry in
// the release, says its hash, and writes nothing in the working tree.
func TestReleaseTakesItsFingerprintAndWritesNothing(t *testing.T) {
	t.Parallel()
	dir := moduleTree(t, false)
	here := repoAt(dir)
	source, err := releaseSource(here)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	carried, err := checkedAndFiled(here, blankConfig(), "v1.0.0", source,
		releaseCheckAsk{}, &out)
	if err != nil || carried.path != fingerprint.Path("v1.0.0") ||
		fingerprint.Verify(carried.body) != nil {
		t.Fatalf("carried %+v, %v\n%s", carried, err, &out)
	}
	for _, line := range []string{"package . code 4 tests 9 statements 1 " +
		"covered 1 coverage 100.0 declared 1 packages-passed 1\n", "commit " + source} {
		if !strings.Contains(carried.body, line) {
			t.Errorf("no %q in\n%s", line, carried.body)
		}
	}
	if !strings.Contains(out.String(), "release: fingerprint ") ||
		!strings.Contains(out.String(), "in the release at "+carried.path) {
		t.Fatalf("did not say it:\n%s", &out)
	}
	if _, err := os.Stat(filepath.Join(dir, fingerprint.Folder)); err == nil {
		t.Fatal("the fingerprint was written in the working tree")
	}
}

// a fingerprint that names a commit other than the release's, or a
// dirty tree, was taken of something else, and the release refuses it.
func TestReleaseRefusesAFingerprintOfAnotherCommit(t *testing.T) {
	t.Parallel()
	const source = "0123456789abcdef0123456789abcdef01234567"
	for _, who := range []fingerprint.Identity{
		{Commit: "89abcdef0123456789abcdef0123456789abcdef"},
		{Commit: source, Dirty: true},
	} {
		made := fingerprint.Build(who, nil, nil, nil)
		if err := fromSource(made, source); !errors.Is(err,
			errFingerprintMoved) {
			t.Errorf("%+v taken for %s: %v", who, source, err)
		}
	}
}

// the anti-test: one of the release's commit, clean, is kept.
func TestAntiReleaseKeepsAFingerprintOfItsSource(t *testing.T) {
	t.Parallel()
	const source = "0123456789abcdef0123456789abcdef01234567"
	made := fingerprint.Build(fingerprint.Identity{Commit: source}, nil,
		nil, nil)
	if err := fromSource(made, source); err != nil {
		t.Errorf("a fingerprint of the source refused: %v", err)
	}
}

// profiledModule is moduleTree's passing module with the profile its
// tests write in place, as the release's checks leave it, and its HEAD.
func profiledModule(t *testing.T) (repo.Repo, string) {
	t.Helper()
	here := repoAt(moduleTree(t, false))
	write(t, here.Path(goProfile),
		"mode: set\nexample.test/fp/one.go:3.1,4.2 1 1\n")
	return here, gitAt(t, here.Dir(), "rev-parse", "HEAD")
}

// moveOn commits nothing new in dir, so HEAD is another commit.
func moveOn(t *testing.T, dir string) {
	t.Helper()
	gitAt(t, dir, "-c", "user.name=test", "-c",
		"user.email=test@example.com", "-c", "commit.gpgsign=false",
		"commit", "-q", "--allow-empty", "-m", "moved")
}

// fileFingerprint of a real module refuses a fingerprint that names a
// commit other than the release's: one asked for another source, and
// one whose HEAD moved on after the source was read.
func TestFileFingerprintRefusesOneOfAnotherCommit(t *testing.T) {
	t.Parallel()
	here, source := profiledModule(t)
	other := strings.Repeat("0", len(source))
	_, err := fileFingerprint(here, "v1", other, &sealing{}, &bytes.Buffer{})
	if !errors.Is(err, errFingerprintMoved) {
		t.Errorf("a fingerprint for another source: %v", err)
	}
	moveOn(t, here.Dir())
	_, err = fileFingerprint(here, "v1", source, &sealing{}, &bytes.Buffer{})
	if !errors.Is(err, errFingerprintMoved) {
		t.Errorf("a fingerprint after HEAD moved: %v", err)
	}
}

// fileFingerprint refuses when HEAD moves while the fingerprint is
// being taken, after it named the source.
func TestFileFingerprintRefusesACommitWhileItIsTaken(t *testing.T) {
	t.Parallel()
	here, source := profiledModule(t)
	seal := &sealing{taking: func() { moveOn(t, here.Dir()) }}
	_, err := fileFingerprint(here, "v1", source, seal, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("a commit while the fingerprint was taken: %v", err)
	}
}

// the anti-test: a fingerprint of the source in a still tree is kept.
func TestAntiFileFingerprintKeepsOneOfItsSource(t *testing.T) {
	t.Parallel()
	here, source := profiledModule(t)
	filed, err := fileFingerprint(here, "v1", source, &sealing{},
		&bytes.Buffer{})
	if err != nil || !strings.Contains(filed.body, "commit "+source) {
		t.Errorf("a fingerprint of the source: %v\n%s", err, filed.body)
	}
}

// fingerprintFixture is stickyFixture's first clone with a Go module of
// one passing test committed, whose .gitignore does not name the
// fingerprint, and the road and dist.
func fingerprintFixture(t *testing.T) (repo.Repo, string, string) {
	t.Helper()
	one, _, road, dist := stickyFixture(t)
	// bin/ is ignored as in every real repository, for go test's coverage
	// profiles; the fingerprint's own path is deliberately not.
	commitFiles(t, one.Dir(), map[string]string{
		".gitignore": "bin/\n",
		"go.mod":     "module example.test/fp\n\ngo " + goLine() + "\n",
		"one.go":     "package fp\n\n// One is one.\nfunc One() int { return 1 }\n",
		"one_test.go": "package fp\n\nimport \"testing\"\n\n" +
			"func TestOne(t *testing.T) {\n" +
			"\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n}\n",
	})
	if _, err := one.Git("check-ignore", "-q",
		fingerprint.Path("v1")); err == nil {
		t.Fatal("the fixture ignores the fingerprint, so proves nothing")
	}
	return one, road, dist
}

// nestedOnly is a module of one passing test in dir, path its import
// path, for a tree with no go.mod at its root.
func nestedOnly(dir, path string) map[string]string {
	return map[string]string{
		dir + "/go.mod": "module " + path + "\n\ngo " + goLine() + "\n",
		dir + "/one.go": "package one\n\n// One is one.\n" +
			"func One() int { return 1 }\n",
		dir + "/one_test.go": "package one\n\nimport \"testing\"\n\n" +
			"func TestOne(t *testing.T) {\n" +
			"\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n}\n",
	}
}

// a release of a tree whose only modules are nested, with no go.mod at
// its root, runs the Go checks and carries a fingerprint of both
// modules' packages, as check would see them.
func TestReleaseOfNestedModulesShipsTheirFingerprint(t *testing.T) {
	t.Parallel()
	one, _, road, dist := stickyFixture(t)
	files := map[string]string{".gitignore": "bin/\n"}
	maps.Copy(files, nestedOnly("left", "example.test/left"))
	maps.Copy(files, nestedOnly("right", "example.test/right"))
	commitFiles(t, one.Dir(), files)
	var out bytes.Buffer
	err := releasePrepare(one, cfgFor(t, "ada", road, dist), "v1",
		releaseCheckAsk{}, &out, testCommit, testBuilt)
	if err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	shipped := gitAt(t, one.Dir(), "show",
		refOf("v1")+":"+fingerprint.Path("v1"))
	for _, line := range []string{"package left ", "package right "} {
		if !strings.Contains(shipped, line) {
			t.Errorf("no %q in the fingerprint:\n%s", line, shipped)
		}
	}
}

// game release of a Go module whose repository does not ignore the
// fingerprint ships it in the release commit dist gets, at its path, as
// taken of the commit released, and leaves the working tree as clean as
// it found it.
func TestReleaseShipsItsFingerprintAndLeavesTheTreeClean(t *testing.T) {
	t.Parallel()
	one, road, dist := fingerprintFixture(t)
	source := gitAt(t, one.Dir(), "rev-parse", "HEAD")
	cfg := cfgFor(t, "ada", road, dist)
	var out bytes.Buffer
	err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, &out,
		testCommit, testBuilt)
	if err == nil {
		err = releasePush(one, cfg, "v1", pushWays{}, &out, testCommit,
			testBuilt)
	}
	status := gitAt(t, one.Dir(), "status", "--porcelain", "-uall")
	if err != nil || status != "" {
		t.Fatalf("%v\n%s\nSTATUS:\n%s", err, &out, status)
	}
	shipped := gitAt(t, dist, "show", "refs/tags/v1:"+fingerprint.Path("v1"))
	if fingerprint.Verify(shipped+"\n") != nil ||
		!strings.Contains(shipped, "commit "+source) {
		t.Errorf("dist's fingerprint:\n%s", shipped)
	}
}

// a module-less tree is checked as before and files no fingerprint.
func TestReleaseOfATreeWithNoModuleFilesNoFingerprint(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "bare")
	here := gitTree(t, dir, map[string]string{"README.md": "hi\n"})
	source, err := releaseSource(here)
	if err != nil {
		t.Fatal(err)
	}
	carried, err := checkedAndFiled(here, blankConfig(), "v1", source,
		releaseCheckAsk{}, &bytes.Buffer{})
	if err != nil || carried != (carriedFile{}) {
		t.Fatalf("carried %+v, %v", carried, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".game5")); err == nil {
		t.Fatal("a fingerprint was filed for a tree with no module")
	}
}

// game fingerprint prints the fingerprint, files nothing, and taken twice
// at one commit gives the same hash.
func TestFingerprintVerbPrintsTheSameHashTwice(t *testing.T) {
	t.Parallel()
	dir := moduleTree(t, false)
	var hashes []string
	for range 2 {
		var out, errs bytes.Buffer
		code := runPzm([]string{"fingerprint"}, dir, t.TempDir(),
			t.TempDir(), strings.NewReader(""), &out, &errs)
		if code != exitOK {
			t.Fatalf("code %d\n%s%s", code, &out, &errs)
		}
		if err := fingerprint.Verify(out.String()); err != nil {
			t.Fatalf("%v\n%s", err, &out)
		}
		_, after, _ := strings.Cut(out.String(), "sha256 ")
		hashes = append(hashes, after[:strings.Index(after, "\n")])
	}
	if hashes[0] != hashes[1] {
		t.Fatalf("hashes differ: %v", hashes)
	}
	if _, err := os.Stat(filepath.Join(dir, fingerprint.Folder)); err == nil {
		t.Fatal("the verb filed a fingerprint")
	}
}

// the anti-test: the verb takes no words, wants a module, and a failing
// test is an error with what go test said, and no fingerprint.
func TestAntiFingerprintVerbRefusals(t *testing.T) {
	t.Parallel()
	for name, then := range map[string]struct {
		dir  string
		args []string
		want string
	}{
		"words": {moduleTree(t, false), []string{"x"}, "takes no words"},
		"module": {gitTree(t, filepath.Join(t.TempDir(), "bare"),
			map[string]string{"a.txt": "b"}).Dir(), nil, "no go.mod"},
		"failing": {moduleTree(t, true), nil, "fails"},
	} {
		var out, errs bytes.Buffer
		code := runPzm(append([]string{"fingerprint"}, then.args...),
			then.dir, t.TempDir(), t.TempDir(), strings.NewReader(""),
			&out, &errs)
		if code == exitOK || strings.Contains(out.String(),
			"fingerprint 2") || !strings.Contains(out.String()+
			errs.String(), then.want) {
			t.Errorf("%s: code %d\n%s%s", name, code, &out, &errs)
		}
	}
}

// the profile of a file outside the module, or none at all, is an error
// and no fingerprint.
func TestAntiFingerprintOfRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	here := repoAt(moduleTree(t, false))
	if _, err := fingerprintOf(here, &sealing{}); err == nil {
		t.Fatal("a fingerprint with no profile")
	}
	write(t, here.Path(goProfile), "mode: set\nexample.test/other/x.go:1.1,2.2 1 1\n")
	_, err := fingerprintOf(here, &sealing{})
	if err == nil || !strings.Contains(err.Error(), "not in module") {
		t.Fatalf("a profile of another module: %v", err)
	}
	_, err = fileFingerprint(here, "v1", "", &sealing{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("a fingerprint filed from a bad profile")
	}
}
