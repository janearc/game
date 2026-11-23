package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// a wanted setting the dotfile gives is in Env, and is never missing.
func TestWantedAndSetIsInTheEnvironment(t *testing.T) {
	t.Parallel()
	cfg, err := folded("set SHELF /shelf\n", "wants SHELF where it is\n")
	if err != nil {
		t.Fatal(err)
	}
	env := cfg.Env()
	if !slices.Equal(env, []string{"SHELF=/shelf"}) {
		t.Errorf("env: %v", env)
	}
	if miss := cfg.Missing(); count.Positive(len(miss)) {
		t.Errorf("a want was missing: %+v", miss)
	}
	wants := cfg.Wants()
	if len(wants) != count.One ||
		wants[count.First].Name() != "SHELF" ||
		wants[count.First].Why() != "where it is" {
		t.Errorf("wants: %+v", wants)
	}
}

// a wanted setting the dotfile does not give is left out of Env and is
// not missing: nothing refuses.
func TestWantedAndUnsetIsAbsentAndNotMissing(t *testing.T) {
	t.Parallel()
	cfg, err := folded("set OTHER x\n", "wants SHELF where it is\n")
	if err != nil {
		t.Fatal(err)
	}
	if env := cfg.Env(); count.Positive(len(env)) {
		t.Errorf("env: %v", env)
	}
	if miss := cfg.Missing(); count.Positive(len(miss)) {
		t.Errorf("a want was missing: %+v", miss)
	}
}

// needs is as it was: a need unset is missing, a need set is in Env, and
// a name both needed and wanted is said once.
func TestNeedsAreUnchangedBesideWants(t *testing.T) {
	t.Parallel()
	cfg, err := folded("set A 1\nset B 2\n",
		"needs A why\nneeds C why\nwants B why\nwants A why\n")
	if err != nil {
		t.Fatal(err)
	}
	if env := cfg.Env(); !slices.Equal(env, []string{"A=1", "B=2"}) {
		t.Errorf("env: %v", env)
	}
	miss := cfg.Missing()
	if len(miss) != count.One || miss[count.First].Name() != "C" {
		t.Errorf("missing: %+v", miss)
	}
}

// the anti-test: a setting the repository does not declare stays out of
// Env, as it does today, wanted or not.
func TestAntiUndeclaredStaysOut(t *testing.T) {
	t.Parallel()
	cfg, err := folded("set SHELF /shelf\n", "wants OTHER why\n")
	if err != nil {
		t.Fatal(err)
	}
	if env := cfg.Env(); count.Positive(len(env)) {
		t.Errorf("an undeclared setting reached env: %v", env)
	}
}

// the anti-test: wants is a repository's, so the dotfile saying it is
// refused, and a wants line with no why is refused as needs is.
func TestAntiWantsOnTheWrongSide(t *testing.T) {
	t.Parallel()
	if _, err := folded("wants SHELF why\n", ""); err == nil ||
		!strings.Contains(err.Error(), "wants is a repository's") {
		t.Errorf("the dotfile declared a want: %v", err)
	}
	if _, err := folded("", "wants SHELF\n"); err == nil {
		t.Error("a want with no why parsed")
	}
	var cfg config.Config
	if count.Positive(len(cfg.Wants())) {
		t.Error("an empty config wants something")
	}
}

// the anti-test: a want unset does not stop a need unset from being
// missing; wants never quiet a refusal.
func TestAntiWantsDoNotQuietANeed(t *testing.T) {
	t.Parallel()
	cfg, err := folded("", "needs A why\nwants A why\n")
	if err != nil {
		t.Fatal(err)
	}
	miss := cfg.Missing()
	if len(miss) != count.One || miss[count.First].Name() != "A" {
		t.Errorf("missing: %+v", miss)
	}
}
