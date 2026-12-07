package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/puzzlemouth/pzm"
)

func runPzmExample(args ...string) {
	var out, errs bytes.Buffer
	code := runPzm(args, "", "", "", strings.NewReader(""), &out, &errs)
	if code != exitOK {
		panic(errs.String())
	}
	line, _, _ := strings.Cut(out.String(), "\n")
	fmt.Println(line)
}

func TestGameToolExamples(t *testing.T) {
	invocation := pzmInvocation{dir: t.TempDir(), whose: t.TempDir(), home: t.TempDir()}
	source := os.DirFS(".")
	if err := pzm.CheckParserImports(source); err != nil {
		t.Fatal(err)
	}
	if _, err := gameTool(invocation).Markdown(source); err != nil {
		t.Fatal(err)
	}
}

func Example_gameTool_check() {
	runPzmExample("check", "--dry-run")
	// Output:
	// would run game check
}

func Example_gameTool_observe() {
	runPzmExample("observe", "--dry-run")
	// Output:
	// would run game observe
}

func Example_gameTool_train() {
	runPzmExample("train", "--dry-run")
	// Output:
	// would run game train
}

func Example_gameTool_mutants() {
	runPzmExample("mutants", "--dry-run")
	// Output:
	// would run game mutants
}

func Example_gameTool_build() {
	runPzmExample("build", "--dry-run")
	// Output:
	// would run game build
}

func Example_gameTool_install() {
	runPzmExample("install", "--dry-run")
	// Output:
	// would run game install
}

func Example_gameTool_aslr() {
	runPzmExample("aslr", "--dry-run")
	// Output:
	// would run game aslr
}

func Example_gameTool_leaks() {
	runPzmExample("leaks", "--dry-run")
	// Output:
	// would run game leaks
}

func Example_gameTool_harden() {
	runPzmExample("harden", "--help")
	// Output:
	// game harden [ARGS]: audits Go source and modules
}

func Example_gameTool_verify() {
	runPzmExample("verify", "--dry-run")
	// Output:
	// would run game verify
}

func Example_gameTool_patch() {
	runPzmExample("patch", "--dry-run")
	// Output:
	// would run game patch
}

func Example_gameTool_run() {
	runPzmExample("run", "--dry-run")
	// Output:
	// would run game run
}

func Example_gameTool_lint() {
	runPzmExample("lint", "--help")
	// Output:
	// game lint [ARGS]: runs the configured lint rules
}

func Example_gameTool_clean() {
	runPzmExample("clean", "--dry-run")
	// Output:
	// would run game clean
}

func Example_gameTool_status() {
	runPzmExample("status", "--help")
	// Output:
	// game status [ARGS]: says which packages need testing, running none
}

func Example_gameTool_reach() {
	runPzmExample("reach", "--dry-run")
	// Output:
	// would run game reach
}

func Example_gameTool_trees() {
	runPzmExample("trees", "--help")
	// Output:
	// game trees [ARGS]: shows the road and dist
}

func Example_gameTool_ready() {
	runPzmExample("ready", "--dry-run")
	// Output:
	// game ready is already a preview.
}

func Example_gameTool_lanes() {
	runPzmExample("lanes", "--help")
	// Output:
	// game lanes [ARGS]: shows who runs and who waits for the machine
}

func Example_gameTool_lane() {
	runPzmExample("lane", "--dry-run")
	// Output:
	// would run game lane
}

func Example_gameTool_test() {
	runPzmExample("test", "--help")
	// Output:
	// game test [ARGS]: runs go test in the tests lane; -- ARGS are go test's
}

func Example_gameTool_history() {
	runPzmExample("history", "--help")
	// Output:
	// game history [ARGS]: shows the latest release and commits
}

func Example_gameTool_push() {
	runPzmExample("push", "--dry-run")
	// Output:
	// would run game push
}

func Example_gameTool_pull() {
	runPzmExample("pull", "--dry-run")
	// Output:
	// would run game pull
}

func Example_gameTool_resolve() {
	runPzmExample("resolve", "--dry-run")
	// Output:
	// would run game resolve
}

func Example_gameTool_merge() {
	runPzmExample("merge", "--dry-run")
	// Output:
	// would run game merge
}

func Example_gameTool_stick() {
	runPzmExample("stick", "--dry-run")
	// Output:
	// would run game stick
}

func Example_gameTool_sticky() {
	runPzmExample("sticky", "--dry-run")
	// Output:
	// would run game sticky
}

func Example_gameTool_unstick() {
	runPzmExample("unstick", "--dry-run")
	// Output:
	// would run game unstick
}

func Example_gameTool_release() {
	runPzmExample("release", "v1", "--dry-run")
	// Output:
	// would run game release
}

func Example_gameTool_sweep() {
	runPzmExample("sweep", "--help")
	// Output:
	// game sweep [ARGS]: checks a tree for what must not ship
}

func Example_gameTool_convert() {
	dir, _ := os.MkdirTemp("", "convert")
	defer os.RemoveAll(dir)
	os.WriteFile(dir+"/.game", []byte("omit drafts\n"), fileMode)
	var out, errs bytes.Buffer
	runPzm([]string{"convert", "--dry-run"}, dir, dir, dir,
		strings.NewReader(""), &out, &errs)
	line, _, _ := strings.Cut(out.String(), "\n")
	fmt.Println(line)
	// Output:
	// would write .game5/omissions/paths.game (1)
}

func Example_gameTool_gpuhandoff() {
	runPzmExample("gpu-handoff", "--dry-run")
	// Output:
	// would run game gpu-handoff
}

func Example_gameTool_gpuwaiters() {
	home, err := os.MkdirTemp("", "game-waiters-example-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	// Give the child its own queue on both macOS and Unix cache layouts.
	for _, cache := range []string{filepath.Join(home, "Library", "Caches"), filepath.Join(home, ".cache")} {
		if err := os.MkdirAll(filepath.Join(cache, "game", "lanes", "gpu"), 0700); err != nil {
			panic(err)
		}
	}
	cmd := exec.Command(os.Args[0], "gpu-waiters")
	cmd.Env = append(os.Environ(), asMain+"=1", "HOME="+home,
		"GAME_HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, ".cache"), laneMark+"=")
	output, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("gpu-waiters: %v: %s", err, output))
	}
	var status struct {
		Version int    `json:"version"`
		State   string `json:"state"`
		Count   int    `json:"count"`
	}
	if err := json.Unmarshal(output, &status); err != nil {
		panic(err)
	}
	fmt.Printf("version %d: %s, %d waiting\n", status.Version, status.State, status.Count)
	// Output:
	// version 1: none, 0 waiting
}
