package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// put files a record for one package of testedTree as it is now.
func put(t *testing.T, dir string, cfg config.Config, fake *goFake,
	name string, rec evidence.Record) {
	t.Helper()
	rec.Key = keyOf(t, dir, cfg, fake, false, name)
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Put(rec); err != nil {
		t.Fatal(err)
	}
}

// putMutation files a mutation result for one package of testedTree
// under its key as it is now.
func putMutation(t *testing.T, dir string, cfg config.Config,
	fake *goFake, name string, made evidence.Mutation) {
	t.Helper()
	key := keyOf(t, dir, cfg, fake, false, name)
	made.Package, made.Sum = key.Package, key.Sum
	if err := openStore(t, dir).PutMutation(made); err != nil {
		t.Fatal(err)
	}
}

// change writes a file of testedTree anew.
func change(t *testing.T, dir, name, body string) {
	t.Helper()
	err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}

// statusOf is what status says of dir, and on errs, and its error.
func statusOf(t *testing.T, dir string, cfg config.Config,
	fake *goFake) (string, string, error) {
	t.Helper()
	var out, errs bytes.Buffer
	err := status(repoAt(dir), cfg, fake.run, &out, &errs)
	return out.String(), errs.String(), err
}

// each standing is said in its columns: a stale, with what moved, b
// current and failed, c never tested; then the tally and the stale cost.
func TestStatusSaysEachStanding(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := dotted(t, "rapid checks 2")
	put(t, dir, cfg, fake, "a", evidence.Record{Passed: true,
		Seconds: 0.5, Coverage: unknown})
	put(t, dir, cfg, fake, "b", evidence.Record{Seconds: 12,
		Coverage: 50})
	putMutation(t, dir, cfg, fake, "a", evidence.Mutation{Score: 99.6,
		Low: 98.8, High: 99.8, Stopped: "interval", Sampled: true})
	putMutation(t, dir, cfg, fake, "b", evidence.Mutation{Score: 99.4,
		Low: 99.4, High: 99.4, Stopped: "every"})
	change(t, dir, "a/a.go", "package a\n\nvar A = 1\n")
	out, errs, err := statusOf(t, dir, cfg, fake)
	want := "" +
		"PACKAGE  STATE         LAST     COVER      COST  RAPID  " +
		"MUTATION\n" +
		"a        stale         passed       -     0.5 s  rapid  " +
		"99.6% (98.8-99.8)\n" +
		"  moved: Source a/a.go\n" +
		"b        current       failed   50.0%      12 s         " +
		"99.4%\n" +
		"c        never tested\n" +
		"1 current, 1 stale, 1 never tested; the stale about 0.5 s " +
		"to run\n"
	if err != nil || out != want || errs != "" {
		t.Errorf("status: %v, said\n%s\nwant\n%s\nerrs %q", err, out,
			want, errs)
	}
}

// after a check, every package check ran is current: check and status
// make the same key.
func TestStatusAfterCheckIsCurrent(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.says = map[string]string{
		"example.com/m/a": "ok  \texample.com/m/a\t0.5s\n",
		"example.com/m/b": "ok  \texample.com/m/b\t0.1s\n" +
			"ok  \texample.com/m/c\t(cached)\n"}
	cfg := dotted(t, "rapid checks 2", "cover 10")
	fake.profiles = map[string]string{
		"example.com/m/a": "mode: set\nexample.com/m/a/a.go:1.1,2.2 1 1\n",
		"example.com/m/b": "mode: set\nexample.com/m/b/b.go:1.1,2.2 1 1\n" +
			"example.com/m/c/c.go:1.1,2.2 1 1\n"}
	if err := check(repoAt(dir), cfg, fake.run, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	out, _, err := statusOf(t, dir, cfg, fake)
	if err != nil || strings.Count(out, " current ") != 3 ||
		!strings.HasSuffix(out, "3 current, 0 stale, 0 never tested\n") {
		t.Errorf("after check: %v, said\n%s", err, out)
	}
}

// anti-test: after a file of b changes, a and b, which link it, are
// stale and name it; c is current.
func TestAntiAChangedFileStalesWhatLinksIt(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := blankConfig()
	for _, name := range testedNames {
		put(t, dir, cfg, fake, name, evidence.Record{Passed: true,
			Seconds: unknown, Coverage: unknown})
	}
	change(t, dir, "b/b.go", "package b\n\nvar B = 1\n")
	out, _, err := statusOf(t, dir, cfg, fake)
	if err != nil || strings.Count(out, "  moved: Source b/b.go\n") != 2 ||
		!strings.Contains(out, "\nc        current ") ||
		!strings.HasSuffix(out, "; the stale cost is not known\n") {
		t.Errorf("after b changed: %v, said\n%s", err, out)
	}
}

// a damaged record is said on errs and read past: under the key now it
// is not current, and a file not named for a sum is skipped.
func TestStatusSaysDamagedRecordsAndReadsPast(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := blankConfig()
	key := keyOf(t, dir, cfg, fake, false, "a")
	folder := filepath.Join(dir, config.Game5, "testing", "results",
		"example.com", "m", "a")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{key.Sum + ".json", "zz.json"} {
		change(t, folder, name, "{")
	}
	out, errs, err := statusOf(t, dir, cfg, fake)
	// a's tests import rapid, and that is said though it never ran
	row := strings.Split(out, "\n")[count.One]
	if err != nil || !slices.Equal(strings.Fields(row),
		[]string{"a", "never", "tested", "rapid"}) {
		t.Errorf("status: %v, said\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(errs), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[count.First],
		"status: .game5/testing/results/example.com/m/a/") {
		t.Errorf("errs %q, want the damaged file twice and zz once", errs)
	}
}

// a store that cannot be read is the error, not a warning.
func TestStatusStopsOnAStoreItCannotRead(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	results := filepath.Join(dir, config.Game5, "testing", "results",
		"example.com", "m")
	if err := os.MkdirAll(results, 0o755); err != nil {
		t.Fatal(err)
	}
	change(t, results, "a", "a file where a folder goes")
	if _, _, err := statusOf(t, dir, blankConfig(), fake); err == nil {
		t.Error("read past a folder that is a file")
	}
	// b has no record under its key now, and an earlier one that cannot
	// be read: Latest's failure, not Get's.
	locked := filepath.Join(results, "b", "00.json")
	if err := os.MkdirAll(filepath.Dir(locked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(locked, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	_, err := standingOf(openStore(t, dir),
		keyOf(t, dir, blankConfig(), fake, false, "b"), &bytes.Buffer{})
	if err == nil || evidence.IsWarning(err) {
		t.Errorf("read past a record it cannot read: %v", err)
	}
}

// openStore is the store of dir, closed when the test ends.
func openStore(t *testing.T, dir string) *evidence.Store {
	t.Helper()
	store, err := evidence.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// with no module, status says so; keys that cannot be made, or a
// repository that cannot be opened, are the error and nothing is said.
func TestStatusWithNothingToKey(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	err := status(repoAt(t.TempDir()), blankConfig(), (&goFake{}).run,
		&out, &bytes.Buffer{})
	if err != nil || !strings.HasPrefix(out.String(), "status: no go.mod") {
		t.Errorf("no module: %v, said %q", err, out.String())
	}
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.packages = "{"
	said, _, err := statusOf(t, dir, blankConfig(), fake)
	if err == nil || said != "" {
		t.Errorf("no keys: %v, said %q", err, said)
	}
	fake = testedFake(t, dir)
	if err := os.Chmod(dir, 0o100); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	said, _, err = statusOf(t, dir, blankConfig(), fake)
	if err == nil || said != "" {
		t.Errorf("a repository not opened: %v, said %q", err, said)
	}
}

func TestStatusSaysItsColumns(t *testing.T) {
	t.Parallel()
	// pairs, not a map: two columns may say the same
	for _, each := range [][2]string{
		{seconds(unknown), "-"}, {seconds(0.25), "0.2 s"},
		{seconds(140.4), "140 s"}, {percent(unknown), "-"},
		{percent(81.25), "81.2%"}, {verdict(true), "passed"},
		{verdict(false), "failed"},
		{shortName("ex.com/m", "ex.com/m"), "."},
		{shortName("ex.com/m", "ex.com/m/a"), "a"},
		{shortName("ex.com/m", "ex.com/mm"), "ex.com/mm"},
	} {
		if each[count.First] != each[count.One] {
			t.Errorf("said %q, want %q", each[count.First],
				each[count.One])
		}
	}
}

// five moved inputs are three named and two more; three are all named.
func TestMovedSaysThreeAndHowManyMore(t *testing.T) {
	t.Parallel()
	var moved []keys.Input
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		moved = append(moved, keys.Input{Kind: keys.Source, Name: name})
	}
	if got := movedSaid(moved); got !=
		"Source a, Source b, Source c, and 2 more" {
		t.Errorf("five: %q", got)
	}
	if got := movedSaid(moved[:mostMoved]); strings.Contains(got,
		"more") {
		t.Errorf("anti-test, three: %q", got)
	}
}

// the tally says the stale cost where known, how many are not, and
// nothing of cost when none is stale.
func TestTallySaysTheStaleCost(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		tally    []int
		cost     float64
		costless int
		want     string
	}{
		{[]int{2, 0, 1}, 0, 0, "2 current, 0 stale, 1 never tested"},
		{[]int{0, 2, 0}, 140, 0, "0 current, 2 stale, 0 never " +
			"tested; the stale about 140 s to run"},
		{[]int{0, 3, 0}, 140, 1, "0 current, 3 stale, 0 never " +
			"tested; the stale about 140 s to run (1 not known)"},
		{[]int{0, 1, 0}, 0, 1, "0 current, 1 stale, 0 never " +
			"tested; the stale cost is not known"},
	} {
		if got := tallySaid(each.tally, each.cost, each.costless); got !=
			each.want {
			t.Errorf("said %q, want %q", got, each.want)
		}
	}
}

// game status is a verb that says there is nothing to key with no module.
func TestStatusIsAVerb(t *testing.T) {
	t.Parallel()
	if !declaredVerb("status") {
		t.Fatal("status is not a verb")
	}
	var out, errs bytes.Buffer
	code := runPzm([]string{"status"}, t.TempDir(), t.TempDir(),
		t.TempDir(), strings.NewReader(""), &out, &errs)
	if code != exitOK || !strings.HasPrefix(out.String(),
		"status: no go.mod") {
		t.Errorf("game status: exit %d, said %q, %q", code,
			out.String(), errs.String())
	}
}

// the one status test that runs go: a module of two packages, a linking
// b, is checked, and status calls both current; a's file changes, and
// only a is stale, naming it.
func TestRealGoCheckThenStatusThenAChange(t *testing.T) {
	t.Setenv("GOWORK", "off")
	linking := "package a\n\nimport \"example.com/m/b\"\n\nvar A = b.B"
	testOf := "\n\nimport \"testing\"\n\nfunc TestIt(*testing.T) {}\n"
	dir := tree(t, map[string]string{
		"go.mod": goMod, "a/a.go": linking + "\n",
		"a/a_test.go": "package a" + testOf,
		"b/b.go":      "package b\n\n// B is b.\nvar B = 1\n",
		"b/b_test.go": "package b" + testOf,
	})
	here := repoAt(dir)
	err := checkInLane(here, blankConfig(), run, &bytes.Buffer{},
		coverAsk{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = status(here, blankConfig(), run, &out, &out)
	if err != nil || !strings.HasSuffix(out.String(),
		"\n2 current, 0 stale, 0 never tested\n") {
		t.Fatalf("after check: %v, said\n%s", err, out.String())
	}
	change(t, dir, "a/a.go", linking+" + 1\n")
	out.Reset()
	err = status(here, blankConfig(), run, &out, &out)
	said := out.String()
	if err != nil || !strings.Contains(said, "\na        stale ") ||
		!strings.Contains(said, "\n  moved: Source a/a.go\n") ||
		!strings.Contains(said, "\nb        current ") ||
		strings.Count(said, "moved:") != count.One {
		t.Errorf("after a changed: %v, said\n%s", err, said)
	}
}

// anti-test: a current package whose mutation result is under an
// earlier key shows none, and a package never tested shows one filed
// under its key now.
func TestAntiACurrentPackageShowsNoEarlierMutation(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := blankConfig()
	putMutation(t, dir, cfg, fake, "b", evidence.Mutation{Score: 99.4,
		Low: 99.4, High: 99.4, Stopped: "every"})
	putMutation(t, dir, cfg, fake, "c", evidence.Mutation{Score: 80,
		Low: 80, High: 80, Stopped: "every"})
	change(t, dir, "b/b.go", "package b\n\nvar B = 1\n")
	put(t, dir, cfg, fake, "b", evidence.Record{Passed: true,
		Seconds: unknown, Coverage: unknown})
	out, _, err := statusOf(t, dir, cfg, fake)
	rows := strings.Split(out, "\n")
	b := strings.Fields(rows[2])
	c := strings.Fields(rows[3])
	if err != nil || b[count.First] != "b" || b[len(b)-count.One] != "-" ||
		c[len(c)-count.One] != "80.0%" {
		t.Errorf("status: %v, said\n%s", err, out)
	}
}

// a damaged mutation result is said on errs and read past, and one that
// cannot be read at all is the error.
func TestStatusReadsPastADamagedMutation(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := blankConfig()
	put(t, dir, cfg, fake, "a", evidence.Record{Passed: true,
		Seconds: unknown, Coverage: unknown})
	key := keyOf(t, dir, cfg, fake, false, "a")
	folder := filepath.Join(dir, config.Game5, "testing", "results",
		"example.com", "m", "a")
	change(t, folder, key.Sum+".mutation.json", "{")
	out, errs, err := statusOf(t, dir, cfg, fake)
	row := strings.Fields(strings.Split(out, "\n")[count.One])
	if err != nil || row[len(row)-count.One] != "-" ||
		!strings.HasPrefix(errs, "status: .game5/testing/results/") {
		t.Errorf("status: %v, said\n%s\nerrs %q", err, out, errs)
	}
	locked := filepath.Join(folder, key.Sum+".mutation.json")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	if _, _, err := statusOf(t, dir, cfg, fake); err == nil {
		t.Error("read past a mutation result it cannot read")
	}
}

// a stale package's newest mutation result that cannot be read is the
// error too, and a damaged one is read past.
func TestStatusOfAStalePackagesMutations(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	cfg := blankConfig()
	put(t, dir, cfg, fake, "a", evidence.Record{Passed: true,
		Seconds: unknown, Coverage: unknown})
	folder := filepath.Join(dir, config.Game5, "testing", "results",
		"example.com", "m", "a")
	change(t, folder, "00.mutation.json", "{")
	change(t, dir, "a/a.go", "package a\n\nvar A = 1\n")
	out, errs, err := statusOf(t, dir, cfg, fake)
	if err != nil || !strings.Contains(errs, "00.mutation.json") ||
		!strings.Contains(out, "\na        stale ") {
		t.Errorf("status: %v, said\n%s\nerrs %q", err, out, errs)
	}
	if err := os.Chmod(filepath.Join(folder, "00.mutation.json"),
		0o000); err != nil {
		t.Fatal(err)
	}
	if _, _, err := statusOf(t, dir, cfg, fake); err == nil {
		t.Error("read past a mutation result it cannot read")
	}
}

func TestStatusSaysAMutationResult(t *testing.T) {
	t.Parallel()
	for _, each := range [][2]string{
		{scoreSaid(evidence.Mutation{Score: 99.44}), "99.4%"},
		{scoreSaid(evidence.Mutation{Score: 99.6, Low: 98.8, High: 99.8,
			Sampled: true}), "99.6% (98.8-99.8)"},
	} {
		if each[count.First] != each[count.One] {
			t.Errorf("said %q, want %q", each[count.First],
				each[count.One])
		}
	}
}
