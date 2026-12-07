// game is the verbs a go project needs that go itself does not know it
// needs: check, build, release and sweep. it runs in any
// shell and needs only git and go. there is no makefile, because game
// does everything a makefile would.
//
// a few verbs run one tool more, and only when asked: tar for release,
// staticcheck for lint, gosec and govulncheck for harden (findings when
// they are missing), nice for a target or a mutants run, docker for
// build docker.
//
// on a Mac, aslr and leaks run otool and leaks, and build runs codesign.
//
// game only prints text. if it ever draws in a window, another program
// will do the drawing.
//
//	game check [--cover] [--html] gofmt -l -w, go vet, go test, exit code kept.
//	                              the tests run once, with a cover profile
//	                              when there is a cover floor or a report
//	                              is asked for. --cover says the coverage
//	                              file by file; --html also writes go's
//	                              html report and says where
//	game test [-- ARGS...]        go test ARGS in the tests lane, in this
//	                              folder; its output and exit code are
//	                              go test's
//	game lane QUEUE -- COMMAND    the command in a lane of the mutants,
//	                              tests or gpu queue, held to its end;
//	                              its output and exit code are its own
//	game lanes                    who has each queue's lanes, how far
//	                              along, and who waits
//	game mutants [--package DIR,...] [--only RE] [--again [FILE]]
//	             [--report FILE] [--workers N] [--timeout DURATION]
//	             [--bench]
//	                              no flag is needed: every outcome is filed
//	                              in .game5/testing/results as it finishes,
//	                              and run again it reuses what is filed and
//	                              runs the rest. --package and --only
//	                              narrow it, --again with no FILE runs the
//	                              survivors filed, --report is an extra
//	                              copy. the last line says where.
//	                              the mutation run: every tested package's
//	                              source changed one small thing at a
//	                              time, its tests run against each change,
//	                              in copies of the tree with go.work off,
//	                              what a relative replace names laid
//	                              beside each copy as it lies on disk.
//	                              survivors, packages that cannot be run
//	                              and stale lines in .mutants are listed
//	                              and are the exit code. .mutants in the
//	                              root names the changes that make no
//	                              difference, NAME :: WHY, one per line.
//	                              --bench runs the suites unchanged, says
//	                              how long the whole would take, and stops.
//	                              each package's suite runs unchanged first,
//	                              with no limit at all, and is timed.
//	                              its mutants get twice that time, not less
//	                              than 10s, and the run says each. a mutant
//	                              that times out counts as killed, and the
//	                              report says it timed out. --timeout sets
//	                              one time for all, and must be at least
//	                              twice the dearest suite's, or the run
//	                              refuses to start and says the timeout to
//	                              give. a package whose tests fail unchanged
//	                              fails the run, naming the tests.
//	                              the copies are made in $TMPDIR when that
//	                              is a folder outside /var/folders, where
//	                              Xcode does not measure coverage, and in
//	                              game/mutants in the user cache folder
//	                              (~/Library/Caches) when it is not. each
//	                              run's copies are in a game-mutants-*
//	                              folder there, removed when the run ends.
//	                              SIGINT or SIGTERM stops the run: the
//	                              workers are stopped, with the go test
//	                              each runs and every process that
//	                              started, --report is written with every
//	                              mutant finished and a first line
//	                              "partial run: N of M mutants not
//	                              reached", the copies are removed, the
//	                              tally is told, and the exit is nonzero
//	game build                    every cmd/* into bin/, stamped with the
//	                              commit and the commit's time; the
//	                              same sources build the same bytes
//	game build NAME               a target the config describes: its steps
//	                              in order, in its directory, under nice,
//	                              the output kept in bin/NAME.log
//	game install [--dir DIR]      copy this game to ~/.local/bin, or the
//	                              directory chosen by GAME_INSTALL_DIR or
//	                              --dir
//	game aslr go                  build, then check the binaries are
//	                              position-independent
//	game leaks go                 build, run under leaks, which catches
//	                              what cgo holds
//	game clean [--cache]          go clean, and bin/ away; --cache also
//	                              forgets go's build and test caches
//	game lint [--look] [--since REV]
//	                              the rules in your config's `lint`
//	                              lines. wide code and shouting are
//	                              counted, and --look lists them.
//	                              --since REV lints only the files added
//	                              or modified between REV and HEAD, and
//	                              staticcheck only their packages
//	game harden                   Go source and modules, held to the
//	                              hardened default
//	game trees                    the road and the dist for this project
//	game ready [RC]               preview unmerged origin branches against
//	                              the current or named local branch; --all
//	                              includes local-only and merged branches
//	game push                     the branch to the road, the dirty remote
//	game pull                     fast-forward this branch from the road
//	game merge BRANCH             merge a named local branch
//	game stick                    claims this repository and pushes the
//	                              claim, refusing on main or a claim
//	                              someone else already holds
//	game sticky                   fast-forwards this branch to the road's
//	                              tip; every build after does the same
//	game unstick                  releases the claim and pushes that
//	game release TAG [--i-mean-it] [--fresh]
//	                              checks the release, reusing Go test
//	                              results unless --fresh, then makes one
//	                              flat commit
//	                              that never has a TODO or REMAINING
//	                              file, however named or deep
//	game release diff TAG         what that commit would publish
//	                              and each file it leaves out
//	game release push TAG         pushes that commit and its tag to dist,
//	                              the clean remote; nothing else goes there.
//	                              the word and the tag read in either
//	                              order; a word release does not know
//	                              stops it and says what was meant
//	game run NAME                 a run the config describes, in the
//	                              foreground, in your terminal, not nice'd;
//	                              tmux's variables are removed, so a
//	                              program that opens its own window
//	                              doesn't think it is inside tmux
//	game run NAME -- ARGS...      game's words end at the --. ARGS go,
//	                              as typed, after the configured ones
//	                              of the run's last step only
//	game sweep [REV] [--since S]  checks the tree at a revision (default
//	                              HEAD) for what must not ship. --since S
//	                              reads only the files added or modified
//	                              between S and that revision
//
// settings come from your ~/.config/game/config first, then from .game
// in the repository, one setting per line. the never-words list, the
// remotes and the values live only in your config. a repository never
// holds them. in ~/.config/game/config:
//
//	author  Ada                         your name; the sweep refuses it
//	                                    in shipped files, and hooks get
//	                                    it as $author
//	words   ~/.config/game/sweep.words  the never-words, baked in by
//	                                    game build when game is built
//	gomaxprocs 2                        the most processors what game starts
//	                                    may use: GOMAXPROCS is held to it
//	                                    for game and its children; a .game
//	                                    may not say it
//	timeout 30m                         how long the project's tests may
//	                                    take: go test gets -timeout=30m
//	game 0.5.0                          the least game your config needs;
//	                                    a .game may say it too, and the
//	                                    .game's stands when both do
//
// and a block per project you build, its lines indented under it:
//
//	project game                        a project of yours
//		road ~/roots/game-road.git   its dirty remote: game push
//		dist git@github.com:ada/game its clean remote: game release
//		set CONTACT ada@example.com  a value it needs
//
// a block may say several road lines and several dist lines. game never
// chooses among them and never uses them all. a verb that needs one is
// told by GAME_ROAD (GAME_DIST for a dist): its number, counting from 1
// in the order the block says them, or the remote as written.
//
// with none set, the block's default is used: road default PATH, or dist
// default PATH, one of each at most, in your config only. without one,
// game asks on a terminal, and otherwise refuses before it does anything.
//
// a stack member whose block has several is refused, default or not.
//
// a var line makes $NAME, or ${NAME}, for the values below it and above
// it in the same file; so do the author, name, license and words lines.
// $$ is a dollar. a var in .game does not reach your config, nor yours
// the .game. a .game that uses vars should say game 0.5.0.
//
//	var HOMES /srv/homes                a variable
//	project puzzlemouth
//		road $HOMES/roots/pm-road.git   two roads and a dist
//		road $HOMES/trees/pm
//		dist https://example.com/pm.git
//
// a hook runs a command after a verb has succeeded, in the repository.
// it is yours: a .game may not say one. game runs it with sh -c and does
// not read its variables; sh does.
//
// sh is given game's environment, your vars, and author, name and verb.
// release means a release pushed, and adds release (the tag) and dist.
// a hook that fails is said on stderr, and the verb still succeeded.
//
//	hook release :: say-so "released $name $release"
//
// if your config has no block for a project, game can still check, build,
// lint and sweep it, but it can't push or release it, because there is
// nowhere to send it. that makes game safe to run on a repository that
// isn't yours, like one you cloned to try.
//
// and in .game, the repository's:
//
//	name    game                        the project, which picks its block
//	game    0.5.0                       the least game it needs, as go.mod's
//	                                    go line does; an older game
//	                                    refuses every verb that reads it
//	needs   CONTACT who to reach        a setting it needs, and why
//	exclude spec-docs/                  left alone by the sweep; repeatable
//	rapid   checks 1000                 under game check, the packages
//	                                    whose tests import rapid run this
//	                                    many checks of each property; in
//	                                    either file
//	lint    width 80                    a lint rule; repeatable. any lint
//	                                    line here replaces all of your
//	                                    config's lint rules
//	target  NAME DIR :: COMMAND ...     a build beyond go's; one line per
//	                                    step, in order. test and test-*
//	                                    targets run before every release
//	run     NAME DIR :: COMMAND ...     a thing to run, the same way
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sweep"
	"github.com/janearc/puzzlemouth/pzm"
)

// build and built are the commit and its time, stamped when game is built.
var (
	build       = "dev"
	built       = ""
	stampedWho  = ""
	stampedSids = ""
)

// cwd is the directory game was run in, which is the repository.
func cwd() string {
	dir, _ := os.Getwd()
	return dir
}

// neverWords is the list of words this run sweeps. internal/never
// includes them when game is built. tests use made-up words here.
//
//ninja:vow decoy a test binary bakes none in, so TestMain gives it some
var neverWords = baked

// baked is the never-words this build was baked with.
func baked() sweep.Never { return sweep.Baked(sweep.Embedded()) }

// a verb is what game runs for its word. it reads its words and flags from
// the pzm call.
type verb func(here repo.Repo, cfg config.Config, call pzm.Call) error

// main is game, run in the directory it was started in.
func main() {
	self, args, _ := verbWord(os.Args) // the first word is game itself
	asked := calledAs{name: self, args: args,
		dir: cwd(), whose: config.Whose(), home: os.Getenv("HOME")}
	code := runPzmMain(args, asked.dir, asked.whose, asked.home,
		os.Stdout, os.Stderr)
	asked.meant(code, os.Stderr)
	os.Exit(code)
}

// game's exit codes, as the shell has defined them: success, a verb's
// failure, and bad usage.
const (
	exitOK     = 0 // defined by the shell: success
	exitFailed = 1 // defined by convention: the verb failed
	exitUsage  = 2 // defined by convention: a word game cannot start on
)

// settle copies the settings this repository needs from your config into
// the environment of whatever game runs, and no others. for build and
// run it says each one still missing on errs, and refuses.
func settle(cfg config.Config, word string, errs io.Writer) error {
	for _, pair := range cfg.Env() {
		name, value, _ := strings.Cut(pair, "=")
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("setting %s: %w", name, err)
		}
	}
	// after the settings: a set line may not undo the limit
	if err := holdProcs(cfg, errs); err != nil {
		return err
	}
	if word != "build" && word != "run" {
		return nil
	}
	miss := cfg.Missing()
	for _, need := range miss {
		fmt.Fprintf(errs, "game: %s is needed: %s\n", need.Name(),
			need.Why())
	}
	if count.Positive(len(miss)) {
		return errors.New("set it in ~/.config/game/config as " +
			"\"set NAME value\"")
	}
	return nil
}

// refusingWords is a verb that takes no words: any word is refused, and
// the refusal says what the verb does.
type refusingWords struct {
	name, about string
	do          func(repo.Repo, config.Config, io.Writer) error
}

// run does the verb on the call's output when it was given no words.
func (refusing refusingWords) run(here repo.Repo, cfg config.Config,
	call pzm.Call) error {
	err := noWords(refusing.name, refusing.about, call.Args())
	if err != nil {
		return err
	}
	return refusing.do(here, cfg, call.Out())
}

// bareVerb is a verb that takes no words.
func bareVerb(
	name, about string,
	do func(repo.Repo, config.Config, io.Writer) error,
) verb {
	return refusingWords{name: name, about: about, do: do}.run
}

// mutantsVerb selects the engine for game mutants.
func mutantsVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	told, err := mutantsAsked(call)
	if err != nil {
		return err
	}
	if told.engine == gomutantsEngine {
		return mutateWithGomutants(here.Dir(), lanesOf(cfg), told, call.Out())
	}
	return mutate(here, cfg, told, call)
}

// run execs a command in a given directory and returns err if nonzero.
func run(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		command := strings.TrimSpace(name + " " + strings.Join(args, " "))
		if msg == "" {
			return out.String(), fmt.Errorf("%s: %w", command, err)
		}
		return out.String(), fmt.Errorf("%s: %w: %s", command, err, msg)
	}
	return out.String(), nil
}

// runner is run, or a test's stand-in for it.
type runner func(dir, name string, args ...string) (string, error)

// noCount is the count of a step that counts nothing.
var noCount int
