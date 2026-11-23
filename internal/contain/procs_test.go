package contain_test

import "testing"

// a world held to a GOMAXPROCS gives it to every worker, as that value.
func TestAHeldWorldCarriesGomaxprocs(t *testing.T) {
	t.Parallel()
	world := worldFor(t, []string{"PATH=/usr/bin"})
	world.Hold("2")
	got, found := valueOf(world.Env("/scratch"), "GOMAXPROCS")
	if !found || got != "2" {
		t.Errorf("GOMAXPROCS is %q (set: %v), want 2", got, found)
	}
}

// a world never held carries none, whatever the caller has: the caller's
// own is not the limit.
func TestAntiAWorldNotHeldCarriesNoGomaxprocs(t *testing.T) {
	t.Parallel()
	world := worldFor(t, []string{"PATH=/usr/bin", "GOMAXPROCS=16"})
	got, found := valueOf(world.Env("/scratch"), "GOMAXPROCS")
	if found {
		t.Errorf("GOMAXPROCS is %q in a world that was not held", got)
	}
}

// holding to nothing is not holding: no empty GOMAXPROCS is given.
func TestAWorldHeldToNothingCarriesNone(t *testing.T) {
	t.Parallel()
	world := worldFor(t, []string{"PATH=/usr/bin"})
	world.Hold("")
	if got, found := valueOf(world.Env("/scratch"), "GOMAXPROCS"); found {
		t.Errorf("GOMAXPROCS is %q after holding to nothing", got)
	}
}
