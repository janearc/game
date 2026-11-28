package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
	"github.com/janearc/game/internal/sample"
)

// scoreOf is a score of a package of testedTree: killed and survived of
// so many run of a total, stopped for why.
func scoreOf(dir string, killed, survived, run, total int,
	why sample.Reason, sampled bool) mutants.Score {
	made := sample.Estimate{Killed: killed, Survived: survived, Run: run,
		Total: total, Seed: 7, Score: 75, Low: 40, High: 95}
	return mutants.NewScore(dir, made, why, sampled)
}

// mutationFor is the mutation result filed for a key in dir.
func mutationFor(t *testing.T, dir string,
	key keys.Key) (evidence.Mutation, bool) {
	t.Helper()
	made, ok, err := openStore(t, dir).GetMutation(key.Package, key.Sum)
	if err != nil {
		t.Fatal(err)
	}
	return made, ok
}

// a mutants run files each keyed package's score under the key made
// before it: a sample with its interval and seed, a census without one.
func TestMutantsFilesEachKeyedScore(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	var errs bytes.Buffer
	pending := beforeMutants(dir, blankConfig(), fake.run, &errs)
	when := time.Unix(1000, 0).UTC()
	pending.file([]mutants.Score{
		scoreOf("a", 3, 1, 5, 9, sample.Interval, true),
		scoreOf("b", 4, 0, 4, 4, sample.Every, false),
	}, when, &errs)
	a, ok := mutationFor(t, dir, keyOf(t, dir, blankConfig(), fake,
		false, "a"))
	if !ok || !a.Sampled || a.Seed != 7 || a.Stopped != "interval" ||
		a.Low != 40 || a.High != 95 || a.Run != 5 || a.Total != 9 ||
		a.Survivors != count.One || !a.When.Equal(when) {
		t.Errorf("a: %+v, ok %v", a, ok)
	}
	b, ok := mutationFor(t, dir, keyOf(t, dir, blankConfig(), fake,
		false, "b"))
	if !ok || b.Sampled || b.Seed != count.Nothing || b.Stopped != "every" {
		t.Errorf("b: %+v, ok %v", b, ok)
	}
	if errs.String() != "" {
		t.Errorf("said %q", errs.String())
	}
}

// anti-test: a package cut short, one with nothing counted, and one not
// keyed are not filed, and nothing is made for them.
func TestAntiMutantsFilesNoScoreThatIsNone(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	pending := beforeMutants(dir, blankConfig(), fake.run, &bytes.Buffer{})
	pending.file([]mutants.Score{
		scoreOf("a", 3, 1, 5, 9, sample.Going, true),
		scoreOf("b", 0, 0, 4, 4, sample.Every, false),
		scoreOf("zz", 4, 0, 4, 4, sample.Every, false),
	}, time.Now(), &bytes.Buffer{})
	if _, err := os.Stat(filepath.Join(dir, config.Game5)); err == nil {
		t.Error("filed a score that is none")
	}
}

// filing never fails a run: a store that cannot be written, or opened,
// is said on errs.
func TestAMutationStoreThatCannotBeWrittenIsSaid(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	pending := beforeMutants(dir, blankConfig(), fake.run, &bytes.Buffer{})
	blocking := filepath.Join(dir, config.Game5)
	if err := os.WriteFile(blocking, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	scores := []mutants.Score{scoreOf("a", 3, 1, 5, 9, sample.Every, false)}
	var errs bytes.Buffer
	pending.file(scores, time.Now(), &errs)
	if !strings.HasPrefix(errs.String(), "mutants: not filed: ") {
		t.Errorf("said %q", errs.String())
	}
	pending.dir = filepath.Join(dir, "nowhere")
	errs.Reset()
	pending.file(scores, time.Now(), &errs)
	if !strings.HasPrefix(errs.String(), "mutants: not filed: ") {
		t.Errorf("a store not there: said %q", errs.String())
	}
}

// anti-test: keys that cannot be made are said, and nothing is filed.
func TestAntiNoKeysFilesNoMutation(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	fake.packages = "{"
	var errs bytes.Buffer
	pending := beforeMutants(dir, blankConfig(), fake.run, &errs)
	if !strings.HasPrefix(errs.String(), "mutants: not filed: ") {
		t.Errorf("said %q", errs.String())
	}
	pending.file([]mutants.Score{scoreOf("a", 3, 1, 5, 9, sample.Every,
		false)}, time.Now(), &errs)
	if _, err := os.Stat(filepath.Join(dir, config.Game5)); err == nil {
		t.Error("filed with no keys")
	}
}

// a directory is under the module, the module's own for ".", and never
// read as a path already whole.
func TestDirImportPath(t *testing.T) {
	t.Parallel()
	for _, each := range [][3]string{
		{"ex.com/m", ".", "ex.com/m"},
		{"ex.com/m", "a/b", "ex.com/m/a/b"},
		{"tiny", "tiny/x", "tiny/tiny/x"},
	} {
		if got := dirImportPath(each[0], each[1]); got != each[2] {
			t.Errorf("%q %q: %q, want %q", each[0], each[1], got,
				each[2])
		}
	}
}

// a bench, and a run narrowed by --only or --again, file no score; a
// bench keys nothing, the others key for their outcomes.
func TestANarrowedRunFilesNoScore(t *testing.T) {
	t.Parallel()
	for _, told := range []mutantArgs{{bench: true}, {only: "F"},
		{again: "r.txt"}, {newest: true}} {
		if told.scoring() {
			t.Errorf("%+v files a score", told)
		}
	}
	if !(mutantArgs{}).scoring() {
		t.Error("a whole run files no score")
	}
	if keyedFor(repoAt(t.TempDir()), blankConfig(),
		mutantArgs{bench: true}) != nil {
		t.Error("a bench was keyed")
	}
}

// a sampled run over the fixture files its one package's estimate under
// the key status makes, with its seed.
func TestASampledRunFilesItsScore(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	report := filepath.Join(t.TempDir(), "r.txt")
	var said bytes.Buffer
	argsMutate(t, repoAt(tiny), []string{"--sample", "--seed", "7",
		"--within", "100", "--workers", "1", "--report", report}, &said)
	checkSampleOutput(t, said.String(), report)
	made, err := testKeys(tiny, config.Config{}, run, false)
	if err != nil || len(made) != count.One {
		t.Fatalf("keys %v: %v", made, err)
	}
	filed, ok := mutationFor(t, tiny, made[count.First])
	if !ok || !filed.Sampled || filed.Seed != 7 ||
		filed.Stopped != "interval" {
		t.Errorf("filed %+v, ok %v", filed, ok)
	}
}

// anti-test: the same run narrowed by --only files nothing.
func TestAntiAnOnlyRunFilesNoScore(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	argsMutate(t, repoAt(tiny), []string{"--sample", "--seed", "7",
		"--within", "100", "--workers", "1", "--only", "Abs"},
		&bytes.Buffer{})
	made, err := testKeys(tiny, config.Config{}, run, false)
	if err != nil || len(made) != count.One {
		t.Fatalf("keys %v: %v", made, err)
	}
	if _, ok := mutationFor(t, tiny, made[count.First]); ok {
		t.Error("a run narrowed by --only filed a score")
	}
}

// a package changed while the run went is named and not filed, under the
// key it had or the key it has; the others are filed.
func TestMutantsFilesNoScoreForAPackageChangedDuringTheRun(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	before := keyOf(t, dir, blankConfig(), fake, false, "c")
	pending := beforeMutants(dir, blankConfig(), fake.run, &bytes.Buffer{})
	change(t, dir, "c/c.go", "package c\n\nvar C = 1\n")
	var errs bytes.Buffer
	pending.file([]mutants.Score{
		scoreOf("a", 3, 1, 5, 9, sample.Every, false),
		scoreOf("b", 4, 0, 4, 4, sample.Every, false),
		scoreOf("c", 4, 0, 4, 4, sample.Every, false),
	}, time.Now(), &errs)
	want := "mutants: not filed: example.com/m/c changed while its " +
		"mutants ran\n"
	if errs.String() != want {
		t.Errorf("said %q, want %q", errs.String(), want)
	}
	for _, key := range []keys.Key{before,
		keyOf(t, dir, blankConfig(), fake, false, "c")} {
		if _, ok := mutationFor(t, dir, key); ok {
			t.Errorf("c was filed under %s", key.Sum)
		}
	}
	for _, name := range []string{"a", "b"} {
		if _, ok := mutationFor(t, dir, keyOf(t, dir, blankConfig(), fake,
			false, name)); !ok {
			t.Errorf("%s was not filed", name)
		}
	}
}

// anti-test: nothing changes during the run, and all three are filed
// and nothing is said.
func TestAntiMutantsFilesAllWhenNothingChanged(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	pending := beforeMutants(dir, blankConfig(), fake.run, &bytes.Buffer{})
	var errs bytes.Buffer
	pending.file([]mutants.Score{
		scoreOf("a", 3, 1, 5, 9, sample.Every, false),
		scoreOf("b", 4, 0, 4, 4, sample.Every, false),
		scoreOf("c", 4, 0, 4, 4, sample.Every, false),
	}, time.Now(), &errs)
	if errs.String() != "" {
		t.Errorf("said %q", errs.String())
	}
	for _, name := range testedNames {
		if _, ok := mutationFor(t, dir, keyOf(t, dir, blankConfig(), fake,
			false, name)); !ok {
			t.Errorf("%s was not filed", name)
		}
	}
}

// keys that cannot be made after the run file nothing, and that is
// said.
func TestMutantsFilesNothingWhenItCannotKeyAfterTheRun(t *testing.T) {
	t.Parallel()
	dir := testedTree(t)
	fake := testedFake(t, dir)
	pending := beforeMutants(dir, blankConfig(), fake.run, &bytes.Buffer{})
	fake.packages = "{"
	var errs bytes.Buffer
	pending.file([]mutants.Score{scoreOf("a", 3, 1, 5, 9, sample.Every,
		false)}, time.Now(), &errs)
	if !strings.HasPrefix(errs.String(), "mutants: not filed: keys "+
		"after the run: ") {
		t.Errorf("said %q", errs.String())
	}
	if _, err := os.Stat(filepath.Join(dir, config.Game5)); err == nil {
		t.Error("filed with no second keys")
	}
}
