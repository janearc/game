package config_test

import (
	"slices"
	"strings"
	"testing"
)

// a block may say several roads and several dists, and each list keeps the
// order the block said them in.
func TestABlockKeepsSeveralRoadsAndDistsInOrder(t *testing.T) {
	src := "var SHARED /srv/homes/shared\n" +
		"var JAGH https://example.com/jagh\n" +
		"project puzzlemouth\n" +
		"\troad $SHARED/roots/puzzlemouth-road.git\n" +
		"\tdist $JAGH/puzzlemouth.git\n" +
		"\troad /second/road.git\n" +
		"\tdist /second/dist.git\n" +
		"\troad /third/road.git\n"
	cfg, err := parsed(src, true)
	if err != nil {
		t.Fatal(err)
	}
	roads := cfg.Remotes(false)["puzzlemouth"]
	wantRoads := []string{"/srv/homes/shared/roots/puzzlemouth-road.git",
		"/second/road.git", "/third/road.git"}
	if !slices.Equal(roads, wantRoads) {
		t.Errorf("roads %q, want %q", roads, wantRoads)
	}
	dists := cfg.Remotes(true)["puzzlemouth"]
	wantDists := []string{"https://example.com/jagh/puzzlemouth.git",
		"/second/dist.git"}
	if !slices.Equal(dists, wantDists) {
		t.Errorf("dists %q, want %q", dists, wantDists)
	}
}

// the same remote said twice in a block is refused at its line: a number
// would name two things.
func TestARemoteNamedTwiceInABlockIsRefused(t *testing.T) {
	_, err := parsed("project p\n\troad /r.git\n\troad /r.git\n", true)
	want := varsHere + ":3: road: /r.git is named twice in the block for p"
	if err == nil || err.Error() != want {
		t.Errorf("refused as %v, want %s", err, want)
	}
}

// a block that names its own project in a remote is still refused.
func TestARemoteThatIsTheBlockNameIsRefused(t *testing.T) {
	_, err := parsed("project p\n\troad p /r.git\n", true)
	if err == nil || !strings.Contains(err.Error(), "takes the url alone") {
		t.Errorf("refused as %v", err)
	}
}
