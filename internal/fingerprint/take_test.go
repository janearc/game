package fingerprint_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/fingerprint"
	"github.com/janearc/game/internal/seal"
)

// module and the two packages of the plan the tests take.
const (
	module = "example.com/m"
	pkgA   = module + "/a"
	pkgB   = module + "/b"
)

// plan is a module of a and b, each keyed, with their tests counted.
func plan() fingerprint.Plan {
	return fingerprint.Plan{Module: module,
		Keys: map[string]fingerprint.Keyed{
			pkgA: {Sum: "keyA", Reusable: true},
			pkgB: {Sum: "keyB", Reusable: true}}}
}

// said is what go test says of a and b both passing.
const said = "ok  \texample.com/m/a\t0.1s\tcoverage: 50.0% of statements\n" +
	"ok  \texample.com/m/b\t0.2s\tcoverage: 50.0% of statements\n"

// profile is the statements of a and b, in two files for a.
func profile() []fingerprint.Cover {
	return []fingerprint.Cover{
		{Dir: "a", Statements: 6, Covered: 3},
		{Dir: "a", Statements: 4, Covered: 4},
		{Dir: "b", Statements: 8, Covered: 1},
	}
}

// opened is a store in a folder of the test's.
func opened(t *testing.T) (*fingerprint.Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := fingerprint.OpenStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, dir
}

// filed runs a first take of the plan, which files both packages.
func filed(t *testing.T, store *fingerprint.Store) fingerprint.Taken {
	t.Helper()
	tests := NewMockTests(gomock.NewController(t))
	tests.EXPECT().Run([]string{pkgA, pkgB}).Return(said, profile(), nil)
	taken, err := fingerprint.Take(store, plan(), tests, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return taken
}

// entryPath is where a's entry is kept.
func entryPath(dir string) string {
	return filepath.Join(dir, fingerprint.SealFolder, pkgA, "entry.game")
}

// the first take runs both and seals each; the second finds both sealed
// at their keys and runs nothing: the mock has no call expected, so a
// call to it fails the test.
func TestAnUntouchedPackageIsNotRun(t *testing.T) {
	store, _ := opened(t)
	first := filed(t, store)
	if len(first.Ran) != 2 || len(first.Reused) != 0 {
		t.Fatalf("first: ran %v, reused %v", first.Ran, first.Reused)
	}
	tests := NewMockTests(gomock.NewController(t))
	second, err := fingerprint.Take(store, plan(), tests, &bytes.Buffer{})
	if err != nil || len(second.Ran) != 0 || len(second.Reused) != 2 {
		t.Fatalf("second: %+v, %v", second, err)
	}
	one := fingerprint.Build(who, sources(), first.Covers, first.Results)
	two := fingerprint.Build(who, sources(), second.Covers, second.Results)
	if one.Hash != two.Hash {
		t.Fatalf("running or reusing changed the hash:\n%s\n%s", one.Text(),
			two.Text())
	}
}

// the entry holds the statements of every file of the package
// and is a game format file sealed as pzm says.
func TestTheEntryHoldsWhatRan(t *testing.T) {
	store, dir := opened(t)
	filed(t, store)
	body, err := os.ReadFile(entryPath(dir))
	if err != nil || seal.Check(string(body)) != seal.Unchanged {
		t.Fatalf("%v\n%s", err, body)
	}
	for _, line := range []string{"package " + pkgA + "\n", "key keyA\n",
		"counts 10 7\n"} {
		if !strings.Contains(string(body), line) {
			t.Errorf("no %q in\n%s", line, body)
		}
	}
	ignore, err := os.ReadFile(filepath.Join(dir, fingerprint.SealFolder,
		".gitignore"))
	if err != nil || string(ignore) != "*\n" {
		t.Fatalf("history is not kept out: %v %q", err, ignore)
	}
	if _, err := os.Stat(entryPath(dir) + ".tmp"); err == nil {
		t.Fatal("a temporary file was left")
	}
}

// A sealed entry written by version 1 can supply coverage to version 2.
func TestLegacyEntryReusesCoverage(t *testing.T) {
	store, dir := opened(t)
	filed(t, store)
	body := "package " + pkgA + "\nkey keyA\ncounts 10 7 3 3\n"
	if err := os.WriteFile(entryPath(dir), []byte(seal.Seal(body, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get(pkgA)
	if err != nil || !ok || got.Statements != 10 || got.Covered != 7 {
		t.Fatalf("legacy entry: %+v, %v, %v", got, ok, err)
	}
}

// the anti-test: a key that moved is a package that runs, alone. each
// input of the key moves its Sum (internal/keys has a test for each); here
// the Sum moves, for each package in turn.
func TestAntiAChangedKeyRunsThatPackageAlone(t *testing.T) {
	for _, moved := range []string{pkgA, pkgB} {
		store, _ := opened(t)
		filed(t, store)
		changed := plan()
		keyed := changed.Keys[moved]
		keyed.Sum += "-moved"
		changed.Keys[moved] = keyed
		tests := NewMockTests(gomock.NewController(t))
		tests.EXPECT().Run([]string{moved}).Return(said, profile(), nil)
		taken, err := fingerprint.Take(store, changed, tests,
			&bytes.Buffer{})
		if err != nil || len(taken.Ran) != 1 || taken.Ran[0] != moved ||
			len(taken.Reused) != 1 {
			t.Fatalf("%s: %+v, %v", moved, taken, err)
		}
	}
}

// the anti-test: a key reuse cannot trust (a module outside the tree), a
// fresh run and an entry for another key run everything.
func TestAntiWhatIsNotTrustedRuns(t *testing.T) {
	store, _ := opened(t)
	filed(t, store)
	unversioned, fresh := plan(), plan()
	unversioned.Keys[pkgA] = fingerprint.Keyed{Sum: "keyA"}
	fresh.Fresh = true
	for name, asked := range map[string]struct {
		plan fingerprint.Plan
		want []string
	}{
		"unversioned": {unversioned, []string{pkgA}},
		"fresh":       {fresh, []string{pkgA, pkgB}},
	} {
		tests := NewMockTests(gomock.NewController(t))
		tests.EXPECT().Run(asked.want).Return(said, profile(), nil)
		if _, err := fingerprint.Take(store, asked.plan, tests,
			&bytes.Buffer{}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// the anti-test: an entry whose stored numbers were edited is not trusted,
// is said on errs by package, and the package runs; one with its seal
// removed or cut off, or that is not an entry, is the same.
func TestAntiATamperedEntryIsNamedAndRun(t *testing.T) {
	for name, then := range map[string]struct {
		edit func(string) string
		said string
	}{
		"edited": {func(body string) string {
			return strings.Replace(body, "counts 10 7", "counts 10 10", 1)
		}, "changed since it was sealed"},
		"unsealed": {func(body string) string { return seal.Body(body) },
			"not sealed"},
		"truncated": {func(body string) string { return body[:len(body)/2] },
			"not sealed"},
		"another's": {func(body string) string {
			return seal.Seal(strings.Replace(seal.Body(body), pkgA, pkgB, 1), "")
		}, "filed for another package"},
		"garbage": {func(string) string { return seal.Seal("what\n", "") },
			"not an entry"},
		"no counts": {func(string) string {
			return seal.Seal("package "+pkgA+"\nkey keyA\ncounts 1 2\n", "")
		}, "not an entry"},
		"no key": {func(string) string {
			return seal.Seal("package "+pkgA+"\ncounts 1 2 3 4\n", "")
		}, "not an entry"},
		"negative": {func(string) string {
			return seal.Seal("package "+pkgA+"\nkey keyA\ncounts -1 2 3 4\n", "")
		}, "not an entry"},
	} {
		store, dir := opened(t)
		filed(t, store)
		body, err := os.ReadFile(entryPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(entryPath(dir),
			[]byte(then.edit(string(body))), 0o644); err != nil {
			t.Fatal(err)
		}
		tests := NewMockTests(gomock.NewController(t))
		tests.EXPECT().Run([]string{pkgA}).Return(said, profile(), nil)
		var errs bytes.Buffer
		taken, err := fingerprint.Take(store, plan(), tests, &errs)
		if err != nil || len(taken.Reused) != 1 || taken.Reused[0] != pkgB ||
			!strings.Contains(errs.String(), pkgA) ||
			!strings.Contains(errs.String(), then.said) ||
			strings.Contains(errs.String(), pkgB) {
			t.Errorf("%s: %+v, %v\nerrs: %s", name, taken, err, &errs)
		}
		again := NewMockTests(gomock.NewController(t))
		if _, err := fingerprint.Take(store, plan(), again,
			&bytes.Buffer{}); err != nil {
			t.Errorf("%s: the run did not file it afresh: %v", name, err)
		}
	}
}

// go test failing is an error and files nothing; a package go did not say
// ok of is not filed either, nor one that moved while the tests ran.
func TestAntiOnlyAPassThatStoodIsFiled(t *testing.T) {
	store, _ := opened(t)
	tests := NewMockTests(gomock.NewController(t))
	boom := errors.New("go test failed")
	tests.EXPECT().Run(gomock.Any()).Return("FAIL\n", nil, boom)
	if _, err := fingerprint.Take(store, plan(), tests,
		&bytes.Buffer{}); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	moving := plan()
	moving.Unmoved = func(pkgs []string) []string { return pkgs[:1] }
	tests = NewMockTests(gomock.NewController(t))
	tests.EXPECT().Run([]string{pkgA, pkgB}).Return(
		"ok  \texample.com/m/a\t0.1s\nFAIL\texample.com/m/b\t0.1s\n",
		profile(), nil)
	if _, err := fingerprint.Take(store, moving, tests,
		&bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for pkg, want := range map[string]bool{pkgA: true, pkgB: false} {
		_, ok, err := store.Get(pkg)
		if err != nil || ok != want {
			t.Errorf("%s: filed %v, want %v (%v)", pkg, ok, want, err)
		}
	}
	moving.Unmoved = func([]string) []string { return nil }
	tests = NewMockTests(gomock.NewController(t))
	tests.EXPECT().Run(gomock.Any()).Return(said, profile(), nil)
	if _, err := fingerprint.Take(store, moving, tests,
		&bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

// the store: a folder that is not there has no entries, an entry that
// cannot be read is an error, and one that cannot be filed is said and
// fails nothing.
func TestStoreEdges(t *testing.T) {
	if _, err := fingerprint.OpenStore(filepath.Join(t.TempDir(), "no"),
		""); err == nil {
		t.Fatal("opened a folder that is not there")
	}
	store, dir := opened(t)
	if _, ok, err := store.Get(pkgA); ok || err != nil {
		t.Fatalf("an entry from nothing: %v %v", ok, err)
	}
	if err := os.MkdirAll(entryPath(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Get(pkgA); err == nil ||
		!strings.Contains(err.Error(), pkgA) {
		t.Fatalf("a folder where the entry goes: %v", err)
	}
	blocked, dir := opened(t)
	if err := os.WriteFile(filepath.Join(dir, ".game5"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	tests := NewMockTests(gomock.NewController(t))
	tests.EXPECT().Run(gomock.Any()).Return(said, profile(), nil)
	if _, err := fingerprint.Take(blocked, plan(), tests, &errs); err != nil ||
		!strings.Contains(errs.String(), "not filed") {
		t.Fatalf("a store that cannot file: %v\n%s", err, &errs)
	}
	session, err := fingerprint.OpenStore(t.TempDir(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Put(fingerprint.Entry{Package: pkgA, Key: "k"}); err != nil {
		t.Fatal(err)
	}
}
