package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/modules"
)

// whyNoKey is what go says when it cannot list a module, on two lines:
// status says the first alone.
const whyNoKey = "go list: replacement directory ./gogpu does not exist\n" +
	"the second line is go's own detail"

// firstWhy is whyNoKey's first line.
const firstWhy = "go list: replacement directory ./gogpu does not exist"

// unkeyable is the runner of fakes, except that go cannot list the
// packages of the module in dir to key them. its tests still run.
func unkeyable(fakes modulesGo, dir string) runner {
	return func(where, name string, args ...string) (string, error) {
		if where == dir && slices.Contains(args, "-deps") {
			return "", errors.New(whyNoKey)
		}
		return fakes.run(where, name, args...)
	}
}

// status with one module that go cannot list says the others as ever,
// and for that module a row whose state is that it cannot be keyed and
// go's first line of why.
func TestStatusSaysAModuleThatCannotBeKeyedAndGoesOn(t *testing.T) {
	t.Parallel()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	by := unkeyable(fakes, filepath.Join(root, azazelRel))
	var out, errs bytes.Buffer
	err := status(repoAt(root), blankConfig(), by, &out, &errs)
	said := out.String()
	if err != nil || errs.Len() != 0 {
		t.Fatalf("status: %v, errs %q", err, errs.String())
	}
	for _, want := range []string{"\na        never tested\n",
		"\nazazel   cannot be keyed: " + firstWhy + "\n",
		"0 current, 0 stale, 1 never tested",
		"; 1 modules that cannot be keyed\n"} {
		if !strings.Contains(said, want) {
			t.Errorf("status lacks %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "second line") {
		t.Errorf("status said more than go's first line:\n%s", said)
	}
}

// the anti-test: when go can list every module, nothing is said of
// keying, and a repository of one module that cannot be listed still
// fails status whole, as it always did.
func TestAntiStatusSaysNothingOfKeyingWhenEveryModuleIsKeyed(t *testing.T) {
	t.Parallel()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	var out bytes.Buffer
	err := status(repoAt(root), blankConfig(), fakes.run, &out,
		&bytes.Buffer{})
	if err != nil || strings.Contains(out.String(), cannotBeKeyed) {
		t.Errorf("status: %v\n%s", err, out.String())
	}
	single := tree(t, map[string]string{"go.mod": rootGoMod,
		"a/a.go": "package a\n", "a/a_test.go": "package a\n"})
	alone := func(where, name string, args ...string) (string, error) {
		return "", errors.New(whyNoKey)
	}
	err = status(repoAt(single), blankConfig(), alone, &bytes.Buffer{},
		&bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), firstWhy) {
		t.Errorf("one module that cannot be keyed: %v", err)
	}
}

// check --stale runs the module that cannot be keyed whole, though
// nothing changed, leaves out the one that is keyed and current, and
// says the module once on the errs the filing was given.
func TestStaleRunsAModuleThatCannotBeKeyedWhole(t *testing.T) {
	t.Parallel()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	fileAcross(t, root, fakes)
	nested := filepath.Join(root, azazelRel)
	by := unkeyable(fakes, nested)
	var out bytes.Buffer
	err := argsCheckBy(t, root, blankConfig(), []string{"--stale"}, by,
		&out)
	if err != nil {
		t.Fatalf("check --stale: %v\n%s", err, out.String())
	}
	if ran := testedRuns(fakes[nested]); len(ran) != 1 {
		t.Errorf("the unkeyed module ran %q", ran)
	}
	if ran := testedRuns(fakes[root]); ran != nil {
		t.Errorf("the keyed, current module ran %q", ran)
	}
	found, err := modules.Find(root)
	if err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	pending := beforeTestsOf(root, found, blankConfig(), by, false, &errs)
	if _, keyed := pending.keyed[keyedRoot]; !keyed ||
		len(pending.keyed) != 1 || strings.Count(errs.String(),
		"check: module azazel "+cannotBeKeyed+firstWhy) != 1 {
		t.Errorf("keyed %v, said %q", pending.keyed, errs.String())
	}
}

// the anti-test: with every module keyed and current, --stale runs
// neither, and the filing says nothing of keying.
func TestAntiStaleRunsNothingWhenEveryModuleIsKeyedAndCurrent(t *testing.T) {
	t.Parallel()
	root := keyedModules(t)
	fakes := keyedFakes(t, root)
	fileAcross(t, root, fakes)
	var out bytes.Buffer
	err := argsCheckBy(t, root, blankConfig(), []string{"--stale"},
		fakes.run, &out)
	nested := filepath.Join(root, azazelRel)
	if err != nil || testedRuns(fakes[root]) != nil ||
		testedRuns(fakes[nested]) != nil {
		t.Errorf("check --stale: %v, ran %q and %q", err,
			testedRuns(fakes[root]), testedRuns(fakes[nested]))
	}
	found, _ := modules.Find(root)
	var errs bytes.Buffer
	beforeTestsOf(root, found, blankConfig(), fakes.run, false, &errs)
	if errs.Len() != 0 {
		t.Errorf("the filing said %q", errs.String())
	}
}

// subModule is a module nested in the fixture whose package links the
// fixture's, the root module, through replace => ../.
var subModule = map[string]string{
	"sub/go.mod": "module subtiny\n\ngo 1.26\n\nrequire tiny v0.0.0\n\n" +
		"replace tiny => ../\n",
	"sub/sub.go": "package sub\n\nimport \"tiny\"\n\n" +
		"// Two is one more than the absolute of minus one.\n" +
		"func Two() int { return tiny.Abs(-1) + 1 }\n",
	"sub/sub_test.go": subTest,
}

// linkedTiny is the fixture with subModule nested in it.
func linkedTiny(t *testing.T) string {
	t.Helper()
	tiny := tinyTree(t)
	for name, text := range subModule {
		path := filepath.Join(tiny, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return tiny
}

// a nested package that imports the root through replace => ../ is
// keyed from the repository: it is not unseen, and an edit to the root
// moves its key. what its outcomes were filed under is reused by a
// second run over the same bytes.
func TestAMutantsKeyOfAPackageThatLinksTheRootIsSeen(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := linkedTiny(t)
	before := moduleKeys(tiny, blankConfig(), run, false)
	key, keyed := before.byDir["sub"]
	if !keyed || key.Unversioned() || len(before.why) != 0 {
		t.Fatalf("sub is keyed %v, %v, why %v", keyed, key.Inputs,
			before.why)
	}
	if _, err := keptRun(t, tiny); err != nil &&
		!strings.Contains(err.Error(), "survived") {
		t.Fatalf("first run: %v", err)
	}
	filed := func() int {
		got, err := openStore(t, tiny).Outcomes(key.Package, key.Sum)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	first := filed()
	said, _ := keptRun(t, tiny)
	if first == 0 || filed() != first || !strings.Contains(lastLine(said),
		"reused") || strings.Contains(lastLine(said), "0 reused") {
		t.Errorf("filed %d then %d, last line %q", first, filed(),
			lastLine(said))
	}
	root := filepath.Join(tiny, "tiny.go")
	body, err := os.ReadFile(root)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(root, append(body, "\n// moved\n"...), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	after := moduleKeys(tiny, blankConfig(), run, false)
	if after.byDir["sub"].Sum == key.Sum {
		t.Error("an edit to the root left the nested key as it was")
	}
}

// the anti-test: keyed as its own tree, as mutants did, the nested
// package is unseen, and an edit to the root leaves its key as it was.
func TestAntiANestedPackageKeyedAsItsOwnTreeIsUnseen(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := linkedTiny(t)
	sub := filepath.Join(tiny, "sub")
	alone, err := testKeys(sub, blankConfig(), run, false)
	if err != nil || len(alone) != 1 || !alone[0].Unversioned() {
		t.Fatalf("keyed alone: %v, %v", alone, err)
	}
	root := filepath.Join(tiny, "tiny.go")
	body, err := os.ReadFile(root)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(root, append(body, "\n// moved\n"...), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	again, err := testKeys(sub, blankConfig(), run, false)
	if err != nil || again[0].Sum != alone[0].Sum {
		t.Errorf("an edit to the root moved a key keyed alone: %v", err)
	}
}
