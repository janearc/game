package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/stack"
	"github.com/janearc/puzzlemouth/pzm"
)

// verifyVerb is game verify, the child a stack member runs.
func verifyVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	return verify(here, cfg, call.Out())
}

// told writes events as JSON lines for the parent to read.
type told struct{ enc *json.Encoder }

// step is one event: a step starting, passing or failing.
func (say told) step(step, state, kind, text string, counted int) error {
	event := stack.Happened(step, state, kind, text, counted)
	if err := say.enc.Encode(event); err != nil {
		return fmt.Errorf("writing verify event: %w", err)
	}
	return nil
}

// failed reports a step's failure and returns the error. a check that
// failed in go test is reported as the test step, so the parent can tell
// flaky from failing.
func (say told) failed(step string, err error) error {
	text := err.Error()
	if step == "check" && strings.Contains(text, "go test") {
		step = "test"
	}
	writeErr := say.step(step, "fail", stack.Kind(text), text, noCount)
	return errors.Join(err, writeErr)
}

// verify is game verify, the child a stack member runs. it runs the
// check where there is a module, with the coverage its tests give, the
// test targets, the build where there are commands, and the lint count,
// and tells each as it happens.
//
// with lint harden in the .game, the harden layers beyond the source
// rules run over what the build left, and a finding fails the member.
func verify(here repo.Repo, cfg config.Config, out io.Writer) error {
	return verifyWith(here, cfg, nil, out)
}

// verifyWith is verify running its tools with by. its check runs the
// tests fresh, never from go's cache: a stack member's pass is a claim.
// they run with a cover profile, and the coverage is told after the
// check.
func verifyWith(here repo.Repo, cfg config.Config, by runner,
	out io.Writer) error {
	say := told{json.NewEncoder(out)}
	if hasModules(here) {
		if err := checkCovered(here, cfg, by, out, say); err != nil {
			return err
		}
	}
	if err := verifyTargets(here, cfg, out, say); err != nil {
		return err
	}
	if err := verifyBuild(here, cfg, by, out, say); err != nil {
		return err
	}
	rules, err := lint.Describe(cfg.Lint())
	if err != nil {
		return say.failed("lint", err)
	}
	found, err := rules.Run(here)
	if err != nil {
		return say.failed("lint", err)
	}
	if err := say.step("lint", "ok", "", "", len(found)); err != nil {
		return err
	}
	if !rules.Harden() {
		return nil
	}
	if err := say.step("harden", "start", "", "", noCount); err != nil {
		return err
	}
	beyond, err := hardenBeyondSource(here.Dir(), by.command())
	if err != nil {
		return say.failed("harden", err)
	}
	if hard := append(hardenOf(found), beyond...); !none(hard) {
		return say.failed("harden", firstToFix(hard))
	}
	return say.step("harden", "ok", "", "", noCount)
}

// verifyBuild is verify's build step, where there are commands. a tree
// whose commands cannot be listed fails the step, saying why, rather
// than passing over it.
func verifyBuild(here repo.Repo, cfg config.Config, by runner,
	out io.Writer, say told) error {
	has, err := hasCommands(here.Dir())
	if err != nil {
		return say.failed("build", err)
	}
	if !has {
		return nil
	}
	if err := say.step("build", "start", "", "", noCount); err != nil {
		return err
	}
	err = buildBinaries(here, cfg, madeBy(here), by.command(), out,
		stdoutColour())
	if err != nil {
		return say.failed("build", err)
	}
	return say.step("build", "ok", "", "", noCount)
}

// checkCovered is verify's check, run fresh with a cover profile, and
// the coverage the tests gave told after it as the cover step: the
// statements they ran, of all the module has. the tests run once; the
// profile is the one check writes and reads for a floor or a report.
func checkCovered(here repo.Repo, cfg config.Config, by runner,
	out io.Writer, say told) error {
	if err := say.step("check", "start", "", "", noCount); err != nil {
		return err
	}
	ask := coverAsk{fresh: true, measure: true}
	if err := checkWith(here, cfg, by, out, ask); err != nil {
		return say.failed("check", err)
	}
	if err := say.step("check", "ok", "", "", noCount); err != nil {
		return err
	}
	files, err := profileFiles(here.Dir())
	if err != nil {
		return say.failed("cover", err)
	}
	var ran, statements int
	for _, file := range files {
		ran += file.ran
		statements += file.count
	}
	return say.enc.Encode(stack.Covering(ran, statements))
}

// verifyTargets runs the test targets in turn, telling each, and stops at
// the first to fail.
func verifyTargets(here repo.Repo, cfg config.Config, out io.Writer,
	say told) error {
	for _, target := range cfg.Targets() {
		if !testTarget(target.Name()) {
			continue
		}
		if err := say.step("test", "start", "", target.Name(),
			noCount); err != nil {
			return err
		}
		err := buildTarget(here, cfg, target.Name(), out)
		if err != nil {
			return say.failed("test", err)
		}
		if err := say.step("test", "ok", "", target.Name(), noCount); err != nil {
			return err
		}
	}
	return nil
}

// firstToFix is the error a harden step fails with: how many there are
// to fix, and the first of them, so the stack's table has something to
// read.
func firstToFix(hard []lint.Finding) error {
	first := 0 // defined by go: a list begins at nothing
	return fmt.Errorf("harden: %d to fix; %s", len(hard), hard[first])
}

// selfVerify is the child a stack member gets: this same game, found with
// executable, running verify in the member's directory.
func selfVerify(
	executable func() (string, error),
) (func(string) *exec.Cmd, error) {
	self, err := executable()
	if err != nil {
		return nil, err
	}
	return verifier(self).child, nil
}

// verifier is game itself, at its own path, to run verify in a member.
type verifier string

// child is the verify a member gets, which runs in its directory.
func (program verifier) child(string) *exec.Cmd {
	return exec.Command(string(program), "verify")
}
