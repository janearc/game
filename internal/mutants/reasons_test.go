package mutants_test

import (
	"context"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// tinyBeside is where the reasons for tiny.go live beside it.
const tinyBeside = ".game5/testing/mutants/tiny.game"

// TestARunLetsByWhatAReasonBesideItsCodeNames: one of Twice's survivors
// has a reason beside tiny.go, and the run marks it equivalent. with
// no .mutants, the rest of what survives still survives, and nothing is
// warned of.
func TestARunLetsByWhatAReasonBesideItsCodeNames(t *testing.T) {
	t.Parallel()
	root := fixture(t, "")
	write(t, root, tinyBeside,
		"Twice: return x * 2 => return x / 2 :: a reason\n")
	report, err := runBefore(t, context.Background(), root, quick(t))
	if err != nil {
		t.Fatal(err)
	}
	counts := countsOf(report)
	lived := survivorsWithNoReasons(t)
	if counts["equivalent"] != count.One ||
		counts["survived"] != count.Last(lived) ||
		count.Positive(len(report.Warnings())) {
		t.Errorf("counts %v, warned %v", counts, report.Warnings())
	}
}

// TestARunWarnsOfReasonsForASourceThatIsGone is the anti-test: reasons
// beside a source that is not there are not read, so every survivor
// survives, and the run warns of the file.
func TestARunWarnsOfReasonsForASourceThatIsGone(t *testing.T) {
	t.Parallel()
	root := fixture(t, "")
	write(t, root, ".game5/testing/mutants/gone.game",
		"Twice: return x * 2 => return x / 2 :: a reason\n")
	report, err := runBefore(t, context.Background(), root, quick(t))
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(report.Warnings(), "\n")
	if countsOf(report)["survived"] != survivorsWithNoReasons(t) ||
		!strings.Contains(said, "gone.go is gone") {
		t.Errorf("counts %v, warned %v", countsOf(report),
			report.Warnings())
	}
}

// survivorsWithNoReasons is how many of tiny's mutants survive when no
// reason lets any by: those nothing holds, and those .mutants would.
func survivorsWithNoReasons(t *testing.T) int {
	t.Helper()
	return int(held(t, "tiny-survived") + held(t, "tiny-equivalent"))
}

// goneChange is a reason for a change tiny.go does not have, so the run
// finds it stale.
const goneChange = "Twice: return x * 3 => return x / 3 :: a reason\n"

// TestAStaleReasonBesideItsCodeNamesItsFile: a reason beside tiny.go
// for a change it no longer has is stale, and the report says the file
// it was read from, not .mutants.
func TestAStaleReasonBesideItsCodeNamesItsFile(t *testing.T) {
	t.Parallel()
	root := fixture(t, "")
	write(t, root, tinyBeside, goneChange)
	report, err := runBefore(t, context.Background(), root, quick(t))
	if err != nil {
		t.Fatal(err)
	}
	stale := report.Stale()
	if len(stale) != count.One ||
		report.StaleIn(stale[count.First]) != tinyBeside {
		t.Errorf("stale %v, from %q", stale, report.StaleIn("tiny.go"))
	}
}

// TestAStaleReasonInMutantsNamesMutants is the anti-test: the same
// reason in .mutants is stale from .mutants.
func TestAStaleReasonInMutantsNamesMutants(t *testing.T) {
	t.Parallel()
	root := fixture(t, "tiny.go "+goneChange)
	report, err := runBefore(t, context.Background(), root, quick(t))
	if err != nil {
		t.Fatal(err)
	}
	stale := report.Stale()
	if len(stale) != count.One ||
		report.StaleIn(stale[count.First]) != ".mutants" {
		t.Errorf("stale %v, from %q", stale, report.StaleIn("tiny.go"))
	}
}
