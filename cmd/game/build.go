package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/never"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sticky"
	"github.com/janearc/puzzlemouth/pzm"
)

// buildVerb is game build. it builds the binaries, a named target, docker or
// the stack, and shows the art after a build that passed.
func buildVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	stack, err := stackAsked(call)
	if err != nil {
		return err
	}
	if call.On("unattended") {
		if err := os.Setenv(unattendedEnv, "1"); err != nil {
			return fmt.Errorf("build: %w", err)
		}
	}
	return buildWord(here, cfg, call.Args(), stack, call.Out(),
		stdoutColour(), os.Executable)
}

// buildWord is what game build does for the word it was given, saying what
// it built on out, and the art too when coloured. a member of a stack is
// verified by the program executable names.
func buildWord(
	here repo.Repo,
	cfg config.Config,
	args []string,
	stack stackAsk,
	out io.Writer,
	coloured bool,
	executable func() (string, error),
) error {
	word, rest, said := verbWord(args)
	if len(rest) != 0 {
		return fmt.Errorf("build takes one target; unexpected %q", rest[0])
	}
	if word != preBuild {
		if err := beforeBuilding(here, cfg, out); err != nil {
			return err
		}
	}
	var err error
	switch {
	case !said:
		err = buildAtCurrentTip(here, cfg, madeBy(here), run, out, coloured)
	case word == "stack":
		child, bad := selfVerify(executable)
		if bad != nil {
			return bad
		}
		err = buildStack(here, cfg, stack, out, child)
	case word == "docker":
		err = buildDocker(here, cfg, exec.Command, out)
	default:
		err = buildTarget(here, cfg, word, out)
	}
	if err == nil && coloured {
		paint(out, here.Dir(), cfg.Named())
	}
	return err
}

// buildBinaries builds every cmd/* into bin/ with a stamp, for --age and
// --who to read. building game itself, it bakes the never-words in first.
//
// the stamp is the commit and its time, never the clock. it names who
// built it and the session lines that end the commits behind it. those
// lines are what the messages say, not a signature.
//
// the tree's path is trimmed, so one builder makes the same bytes from
// the same sources in any tree. -X writes the builder in, so two
// builders make two binaries.
//
// while the repository is claimed, a build first fast-forwards this
// branch to the road's tip as game sticky does. it reports what moved.
// every binary it builds after that is marked sticky build in its own
// colour.
//
// the binaries are built by maker, with go run by by, and each one built
// is said on out, in its colour when coloured.
func buildBinaries(here repo.Repo, cfg config.Config, maker string,
	by runner, out io.Writer, coloured bool) error {
	if _, err := syncClaimedBuild(here, cfg, out); err != nil {
		return err
	}
	return buildAtCurrentTip(here, cfg, maker, by, out, coloured)
}

// buildAtCurrentTip builds the tree selected before running its pre-build.
func buildAtCurrentTip(here repo.Repo, cfg config.Config, maker string,
	by runner, out io.Writer, coloured bool) error {
	stuck, err := isStuck(here)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(here.Path("cmd"))
	if err != nil {
		return fmt.Errorf("no cmd/ directory to build")
	}
	commit, stamp := stamped(here, maker)
	if err := makeBin(here.Dir()); err != nil {
		return fmt.Errorf("build: make bin: %w", err)
	}
	if err := bakeNever(here, cfg, out); err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		program := filepath.Join("bin", name)
		if cfg.Named() == "game" && name == "game" && isGameModule(here) {
			if err := buildSelf(here, stamp, by, out); err != nil {
				return err
			}
		} else {
			_, err := by(here.Dir(), "go", "build", "-trimpath", "-ldflags",
				stamp, "-o", program, "./cmd/"+name)
			if err != nil {
				return err
			}
			if err := signGo(here.Dir(), program, by, runtime.GOOS); err != nil {
				return err
			}
		}
		verb := "build"
		if stuck {
			verb = "sticky build"
		}
		line := fmt.Sprintf("%s: bin/%s %s", verb, name, commit)
		if stuck {
			line = stickyColour(line, coloured)
		}
		fmt.Fprintln(out, line)
	}
	return nil
}

// madeBy is who is building here: the first valid known agent session and
// this machine. A human shell has no session unless one was supplied.
func madeBy(here repo.Repo) string {
	host, _ := os.Hostname()
	for _, name := range []string{"CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID", "KEEL_SID"} {
		if sid := os.Getenv(name); sessionID.MatchString(sid) {
			return builder(here, sid, host)
		}
	}
	return builder(here, "", host)
}

// bakeNever puts game's configured never-word hashes where go embeds them,
// in this process, and says what it did on out. only game itself has them.
func bakeNever(here repo.Repo, cfg config.Config, out io.Writer) error {
	if cfg.Named() != "game" {
		return nil
	}
	said, err := never.Bake(cfg.Words(), here.Dir())
	if err != nil {
		return fmt.Errorf("never: %w", err)
	}
	fmt.Fprintln(out, "never:", said)
	return nil
}

// shortCommit is the short hash of HEAD, marked dirty when the tree is.
func shortCommit(here repo.Repo) string {
	commit, _ := here.Git("rev-parse", "--short", "HEAD")
	if clean, _ := here.Clean(); !clean {
		commit += "-dirty"
	}
	return commit
}

// stamped is the commit a build is at, marked dirty when the tree is,
// and the linker flags that write it, its time, its maker and the
// session lines into the binary.
//
// The maker and the sessions go under every name a main package keeps
// them by: puzzlemouth's who and sids, the sessions five projects
// declare, and game's own stampedWho and stampedSids. The linker passes
// over a name a program does not declare.
func stamped(here repo.Repo, maker string) (commit, stamp string) {
	commit = shortCommit(here)
	when, _ := here.Git("log", "-1", "--format=%cI")
	sids := sessions(here)
	tag := releaseAt(here)
	stamp = fmt.Sprintf("-X main.build=%s -X main.built=%s "+
		"-X main.stampedVersion=%s", commit, when, tag)
	for _, name := range []string{"who", "stampedWho"} {
		stamp += fmt.Sprintf(" -X 'main.%s=%s'", name, maker)
	}
	for _, name := range []string{"sids", "sessions", "stampedSids"} {
		stamp += fmt.Sprintf(" -X main.%s=%s", name, sids)
	}
	return commit, stamp
}

// releaseAt is the release tag HEAD is at, such as v0.4.6, or nothing
// when HEAD is at none, or the tree is dirty and so is not the release.
//
// a tag behind HEAD says nothing: a release is tagged on the dist, so a
// build from the road finds only old tags, and would take itself for
// older than it is.
func releaseAt(here repo.Repo) string {
	if clean, _ := here.Clean(); !clean {
		return ""
	}
	tag, err := here.Git("describe", "--tags", "--exact-match",
		"--match", "v[0-9]*.[0-9]*.[0-9]*")
	if err != nil {
		return ""
	}
	return tag
}

// signer is the program that signs a Go binary on a Mac.
const signer = "codesign"

// signGo signs a Go binary ad hoc on a Mac, so one built for Intel is
// signed as the linker already signs one for Apple silicon. Elsewhere
// there is no codesign and nothing to do.
//
// the hardened runtime is left off: it brings library validation, which
// refuses any dylib a cgo program loads that is not signed by the same
// identity, and ad hoc is no identity at all.
//
// goos is the operating system the binary is signed on.
func signGo(dir, program string, by runner, goos string) error {
	if goos != "darwin" {
		return nil
	}
	_, err := by(dir, signer, "-s", "-", "-f", program)
	return err
}

// syncClaimedBuild advances a paired binary build before inputs are selected.
func syncClaimedBuild(here repo.Repo, cfg config.Config, out io.Writer) (bool, error) {
	stuck, err := isStuck(here)
	if err != nil || !stuck {
		return false, err
	}
	return syncBuild(here, cfg, out)
}

// syncBuild is the fast-forward a build does while the repository is
// claimed, saying on out what it merged. see README.md, "human-agent
// pairing".
func syncBuild(here repo.Repo, cfg config.Config, out io.Writer) (bool, error) {
	mine, held := cfg.Mine()
	roads := mine.Roads()
	if !held || count.None(len(roads)) {
		return false, nil
	}
	con := consoleOf(out)
	road, err := roadFor(here, cfg, con)
	if err != nil {
		return false, err
	}
	branch, err := here.Branch()
	if err != nil {
		return false, fmt.Errorf("no branch to sync: %w", err)
	}
	tip, moved, err := sticky.Sync(here, road, branch)
	if err != nil {
		return false, err
	}
	if moved {
		fmt.Fprintf(out, "build: updates from %s merged\n",
			repo.Short(tip))
	}
	return moved, nil
}

// stickyColour returns the line in a sticky build's colour when coloured,
// which colour decides as it does for paint: only to a terminal, and
// never with NO_COLOR set.
func stickyColour(line string, coloured bool) string {
	if !coloured {
		return line
	}
	return "\x1b[36m" + line + "\x1b[0m"
}

// buildDocker builds an image of this repository, starting docker with
// start and saying what it built on out.
func buildDocker(here repo.Repo, cfg config.Config,
	start func(string, ...string) *exec.Cmd, out io.Writer) error {
	if _, err := os.Stat(here.Path("Dockerfile")); err != nil {
		return fmt.Errorf("no Dockerfile to build")
	}
	name := cfg.Named()
	commit := shortCommit(here)
	image := name + ":" + commit
	cmd := start("docker", "build", "-t", image, ".")
	cmd.Dir, cmd.Stdout, cmd.Stderr = here.Dir(), out, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker build %s: %w", image, err)
	}
	fmt.Fprintf(out, "build docker: %s\n", image)
	declared := len(cfg.Needs()) + len(cfg.Wants())
	if count.None(declared) {
		return nil
	}
	var yaml strings.Builder
	fmt.Fprintf(
		&yaml,
		"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  "+
			"name: %s-settings\ndata:\n",
		name,
	)
	for _, kv := range cfg.Env() {
		key, value, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&yaml, "  %s: %q\n", key, value)
	}
	filename := name + "-settings.yaml"
	if err := writeDockerSettings(here, filename,
		[]byte(yaml.String())); err != nil {
		return err
	}
	path := here.Path("bin", filename)
	fmt.Fprintf(
		out,
		"build docker: the settings it needs are in %s, for "+
			"the cluster, not the image\n",
		path,
	)
	return nil
}

// writeDockerSettings pins the checkout and bin while it writes settings.
func writeDockerSettings(
	here repo.Repo, name string, settings []byte,
) (result error) {
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, root.Close()) }()
	if err := root.MkdirAll("bin", binMode); err != nil {
		return fmt.Errorf("build: make bin: %w", err)
	}
	bin, err := root.OpenRoot("bin")
	if err != nil {
		return fmt.Errorf("build: open bin: %w", err)
	}
	defer func() { result = errors.Join(result, bin.Close()) }()
	return writeSettings(bin, name, settings)
}

// writeSettings replaces the settings with a private file. WriteFile would
// keep a pre-existing file's mode, which could expose the new settings.
func writeSettings(bin *os.Root, name string, settings []byte) (result error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return fmt.Errorf("invalid settings filename %q", name)
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	staged := fmt.Sprintf(".game-settings-%x", token)
	file, err := bin.OpenFile(staged,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	moved := false
	defer func() {
		if moved {
			return
		}
		if err := bin.Remove(staged); err != nil &&
			!errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result,
				fmt.Errorf("remove staged settings: %w", err))
		}
	}()
	_, writeErr := file.Write(settings)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := bin.Rename(staged, name); err != nil {
		return err
	}
	moved = true
	return nil
}
