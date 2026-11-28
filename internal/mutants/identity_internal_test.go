package mutants

import (
	"os"
	"path/filepath"
	"testing"
)

// twoLess is a function with the same comparison twice.
const twoLess = `package p

func F(i, n int) bool {
	if i < n {
		println(i)
	}
	if i < n {
		println(i)
	}
	return false
}
`

// two changes of the same text in one function are two mutants: told
// apart by the occurrence and by the sum, which the mutated source
// makes differ, and not by the line.
func TestTwoChangesOfTheSameTextInOneFunctionAreTwoMutants(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "p.go"), []byte(twoLess),
		0o644); err != nil {
		t.Fatal(err)
	}
	found, err := of(root, "p.go")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string][]Mutant{}
	for _, mutant := range found {
		byName[mutant.Name()] = append(byName[mutant.Name()], mutant)
	}
	var same []Mutant
	for _, group := range byName {
		if len(group) >= 2 {
			same = group
		}
	}
	if len(same) != 2 {
		t.Fatalf("the two comparisons gave %d mutants of one name",
			len(same))
	}
	one, other := same[0], same[1]
	if one.Identity() == other.Identity() ||
		one.Sum("k") == other.Sum("k") {
		t.Errorf("two mutants of one text share %q or a sum",
			one.Identity())
	}
	if one.Identity() != one.Name() {
		t.Errorf("the first of a name is known by it: %q", one.Identity())
	}
}

// the anti-test: a change that is the only one of its text is known by
// its name alone.
func TestALoneChangeIsKnownByItsName(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	one := "package p\n\nfunc F(i, n int) bool { return i < n }\n"
	if err := os.WriteFile(filepath.Join(root, "p.go"), []byte(one),
		0o644); err != nil {
		t.Fatal(err)
	}
	found, err := of(root, "p.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, mutant := range found {
		if mutant.Identity() != mutant.Name() {
			t.Errorf("%q is known as %q", mutant.Name(), mutant.Identity())
		}
	}
}
