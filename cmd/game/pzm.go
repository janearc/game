package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/signature"
	"github.com/janearc/puzzlemouth/pzm"
	pv "github.com/janearc/puzzlemouth/verb"
)

type pzmFlagKind int

const (
	pzmSwitch pzmFlagKind = iota
	pzmValue
)

type pzmFlag struct {
	name string
	help string
	kind pzmFlagKind
}

// declare gives pzm the flag's name, kind and help.
func (flag pzmFlag) declare() pzm.Flag {
	name, help := pv.Name(flag.name), pv.Help(flag.help)
	if flag.kind == pzmSwitch {
		return pzm.Switch(name, pv.NoShort, help)
	}
	return pzm.Value(name, pv.NoShort, help)
}

// switchFlag describes a flag that takes no value.
func switchFlag(name, help string) pzmFlag {
	return pzmFlag{name: name, help: help, kind: pzmSwitch}
}

// fromHelp is what every --from says: its values, and its default.
const fromHelp = "where stack members come from: dist (the default) or road"

// valueFlag describes a flag that takes one word.
func valueFlag(name, help string) pzmFlag {
	return pzmFlag{name: name, help: help, kind: pzmValue}
}

var (
	checkPzmFlags = []pzmFlag{
		switchFlag("cover", "say the Go coverage, file by file"),
		switchFlag("html", "write Go's html report, say where; "+
			"implies --cover"),
		switchFlag("stale", "run only the packages whose tests need "+
			"running"),
	}
	reachPzmFlags = []pzmFlag{
		switchFlag("collect",
			"run each test of the package alone; file its reach"),
		valueFlag("workers", "tests a collection runs at once"),
	}
	mutantPzmFlags = []pzmFlag{
		valueFlag("package", "packages by directory, comma apart, as "+
			"the run names them"),
		valueFlag("only", "narrow the mutants by a regexp on "+
			"file:function"),
		valueFlag("again", "a report's survivors; with no path, the "+
			"store's"),
		valueFlag("report", "an extra copy of the report, here"),
		valueFlag("workers", "mutants at once; the default is the "+
			"machine's"),
		valueFlag("timeout", "override the measured time, for all "+
			"mutants"),
		switchFlag("bench", "estimate the run without mutating"),
		switchFlag("sample", "run a sample, not every mutant"),
		valueFlag("within",
			"stop a sample when the interval is this many points"),
		valueFlag("budget",
			"stop a sample when this many seconds are spent"),
		valueFlag("seed", "the seed a sample is drawn from"),
		switchFlag("whole",
			"sample the run as one draw, stopped on its interval"),
	}
	releasePzmFlags = []pzmFlag{
		switchFlag("i-mean-it", "release over lint findings"),
		valueFlag("from", fromHelp),
		switchFlag("publish", "confirm that the dist is public"),
		switchFlag("sign",
			"sign the tag with your own git signing key"),
		switchFlag("pr", "push a release branch and open a GitHub PR"),
	}
	legacyLongFlags = map[string]bool{
		"again": true, "bench": true, "cache": true, "count": true,
		"dry": true, "from": true, "here": true, "i-mean-it": true,
		"look": true, "only": true, "parallel": true, "publish": true,
		"report": true, "timeout": true, "workers": true,
	}
)

type pzmVerb struct {
	name       string
	help       string
	do         verb
	facts      pv.Facts
	flags      []pzmFlag
	flagsAfter bool
}

// readFacts states that a verb only reads, with the load given.
func readFacts(load pv.Load) pv.Facts {
	return pv.NewFacts(pv.WritesNothing, pv.LeavesAlone,
		pv.ThisMachine, pv.NoOne, load)
}

// readRemoteFacts states that a verb reads outside at full load.
func readRemoteFacts() pv.Facts {
	return pv.NewFacts(pv.WritesNothing, pv.LeavesAlone,
		pv.Outside, pv.NoOne, pv.FullCPU)
}

// writeFacts states that a verb changes the tree at full load.
func writeFacts(reach pv.Reach) pv.Facts {
	return pv.NewFacts(pv.WritesTree, pv.Changes, reach,
		pv.NoOne, pv.FullCPU)
}

// cleanFacts states that clean deletes build output at full load.
func cleanFacts() pv.Facts {
	return pv.NewFacts(pv.WritesTree, pv.Deletes,
		pv.ThisMachine, pv.NoOne, pv.FullCPU)
}

type pzmFactSet struct {
	readLight, readHeavy    pv.Facts
	writeLocal, writeRemote pv.Facts
}

// pzmVerbs is every game command declared once for the parser.
func pzmVerbs() []pzmVerb {
	facts := pzmFactSet{
		readLight:   readFacts(pv.Light),
		readHeavy:   readFacts(pv.FullCPU),
		writeLocal:  writeFacts(pv.ThisMachine),
		writeRemote: writeFacts(pv.Outside),
	}
	return slices.Concat(pzmBasicVerbs(facts), pzmAuditVerbs(facts),
		pzmWorkVerbs(facts), pzmRemoteVerbs(facts))
}

// pzmBasicVerbs is the commands for an ordinary local build.
func pzmBasicVerbs(facts pzmFactSet) []pzmVerb {
	return []pzmVerb{
		{name: "check", help: "runs gofmt, vet and tests",
			do: checkVerb, facts: facts.writeLocal,
			flags: checkPzmFlags},
		{name: "test",
			help: "runs go test in the tests lane; -- ARGS are " +
				"go test's",
			do: testVerb, facts: facts.readHeavy},
		{name: "mutants", help: "runs mutation tests",
			do: mutantsVerb, facts: facts.writeLocal,
			flags: mutantPzmFlags},
		{name: "build", help: "builds commands, targets or the stack",
			do: buildVerb, facts: facts.writeLocal,
			flags: []pzmFlag{
				valueFlag("from", fromHelp),
				valueFlag("parallel", "members built at once"),
				switchFlag("here",
					"build members already in this clone"),
				switchFlag("unattended",
					"skip pre-build, on a machine that cannot meet it"),
			}},
		{name: "install", help: "installs this module's built commands",
			do: installVerb, facts: pv.NewFacts(
				pv.WritesTo("the installation directory"), pv.Changes,
				pv.ThisMachine, pv.NoOne, pv.Light),
			flags: []pzmFlag{valueFlag("dir", "installation directory")}},
	}
}

// pzmAuditVerbs is the commands that measure and audit Go builds.
func pzmAuditVerbs(facts pzmFactSet) []pzmVerb {
	return []pzmVerb{
		{name: "aslr", help: "checks binaries for PIE",
			do: aslrVerb, facts: facts.writeRemote},
		{name: "leaks", help: "checks Go code for leaks",
			do: leaksVerb, facts: facts.writeRemote},
		{name: "harden", help: "audits Go source and modules",
			do: hardenVerb, facts: facts.readHeavy},
	}
}

// pzmWorkVerbs is the commands for a tree and its configured work.
func pzmWorkVerbs(facts pzmFactSet) []pzmVerb {
	return []pzmVerb{
		{name: "verify", help: "verifies one stack member",
			do: verifyVerb, facts: facts.writeLocal},
		{name: "patch", help: "lays a patch series",
			do: patchVerb, facts: facts.writeLocal,
			flags: []pzmFlag{
				valueFlag("from", fromHelp),
				switchFlag("dry",
					"say whether each patch would land"),
			}},
		{name: "run",
			help: "runs a configured run; NAME -- ARGS gives " +
				"its last step ARGS",
			do: runVerb, facts: facts.writeRemote,
			flags: []pzmFlag{valueFlag("measure",
				"write per-step timing evidence under DIR")}},
		{name: "lint", help: "runs the configured lint rules",
			do: inTestsLane(lintVerb), facts: facts.readHeavy,
			flags: []pzmFlag{
				switchFlag("count",
					"show tallies without findings"),
				switchFlag("look", "list every finding"),
			}},
		{name: "clean", help: "removes build output and caches",
			do: cleanVerb, facts: cleanFacts(),
			flags: []pzmFlag{
				switchFlag("cache",
					"forget Go's build and test caches"),
			}},
		{name: "status",
			help: "says which packages need testing, running none",
			do:   withoutWords(statusVerb), facts: facts.readLight},
		{name: "reach",
			help: "says which tests a change reaches; " +
				"--collect files evidence",
			do: reachVerb, facts: facts.writeLocal,
			flags: reachPzmFlags},
		{name: "trees", help: "shows the road and dist",
			do: withoutWords(trees), facts: facts.readLight},
		{name: "ready", help: "previews unmerged origin branches against " +
			"current or named branch",
			do: readyVerb, facts: pv.NewFacts(pv.WritesTo("a temporary repository"),
				pv.Changes, pv.Outside, pv.NoOne, pv.FullCPU),
			flags: []pzmFlag{switchFlag("all", "also show local-only and merged branches")}},
		{name: "lanes",
			help: "shows who runs and who waits for the machine",
			do:   withoutWords(laneBoard), facts: facts.readLight},
		{name: "lane",
			help: "runs a command in a lane: QUEUE -- COMMAND",
			do:   laneVerb, facts: facts.writeRemote,
			flags: []pzmFlag{switchFlag("priority",
				"ask the operator to approve one priority admission")}},
		{name: "gpu-handoff",
			help: "hands a GPU lane to a trusted guardian; success is readiness only",
			do:   gpuHandoffVerb, facts: facts.writeRemote,
			flags: []pzmFlag{valueFlag("forward-fd", "pass an inherited file descriptor to the guardian")}},
		{name: "gpu-waiters", help: "reports GPU queue waiters as JSON",
			do: gpuWaitersVerb, facts: facts.readLight},
		{name: "convert", help: "writes .game5 from .game",
			do: convertVerb, facts: facts.writeLocal},
		{name: "signature",
			help: "counts lines by directory; --write files it",
			do:   signatureVerb, facts: facts.writeLocal,
			flags: []pzmFlag{switchFlag("write",
				"also write "+signature.Analysis)}},
		{name: "history", help: "shows the latest release and commits",
			do: whoVerb, facts: readRemoteFacts()},
	}
}

// pzmRemoteVerbs is the commands for releases and the other checks.
func pzmRemoteVerbs(facts pzmFactSet) []pzmVerb {
	return []pzmVerb{
		{name: "push", help: "pushes this branch to the road",
			do: withoutWords(pushRoad), facts: facts.writeRemote},
		{name: "pull", help: "fast-forwards; pull preview or pull merge the road",
			do: pullVerb, facts: facts.writeRemote,
			flags: []pzmFlag{
				switchFlag("preview", "preview without changing the checkout"),
				switchFlag("sign", "sign the resulting merge commit"),
				valueFlag("expect", "with pull merge, require this full road commit"),
				valueFlag("expect-head", "with pull merge, require this full local commit"),
			}},
		{name: "resolve", help: "prepares a conflict-resolution candidate",
			do: resolveVerb, facts: facts.writeLocal},
		{name: "merge", help: "merges a branch or finishes a merge",
			do: mergeVerb, facts: facts.writeLocal,
			flags: []pzmFlag{
				switchFlag("sign", "sign the merge commit"),
				switchFlag("continue", "finish a resolved merge"),
				switchFlag("abort", "abandon the current merge"),
			}},
		{name: "stick", help: "claims this repository",
			do:    bareVerb("stick", aboutStick, stick),
			facts: facts.writeRemote},
		{name: "sticky", help: "fast-forwards to the road's tip",
			do:    bareVerb("sticky", aboutSticky, follow),
			facts: facts.writeRemote},
		{name: "unstick", help: "releases this repository's claim",
			do:    bareVerb("unstick", aboutUnstick, unstick),
			facts: facts.writeRemote},
		{name: "release", help: "prepares, diffs or pushes a release",
			do: releaseVerb, facts: facts.writeRemote,
			flags: releasePzmFlags, flagsAfter: true},
		{name: "sweep", help: "checks a tree for what must not ship",
			do: inTestsLane(sweepVerb), facts: facts.readHeavy},
	}
}

type pzmInvocation struct {
	dir, whose, home string
}

type declaredPzmVerb struct {
	invocation pzmInvocation
	described  pzmVerb
}

// run loads the repository and runs one declared command.
func (declared declaredPzmVerb) run(call pzm.Call) error {
	dry := declared.described.facts.WritesAnything() && call.DryRun()
	releasing := declared.described.name == "release"
	if dry && releasing {
		if err := dryRefusal(call); err != nil {
			return err
		}
	}
	planning := dry && releasing && asksPush(call)
	converting := dry && declared.described.name == "convert"
	if dry && declared.described.name == "ready" {
		_, err := fmt.Fprintln(call.Out(), "game ready is already a preview.\n"+
			"Run game ready [BRANCH] to fetch origin and see unmerged branches.\n"+
			"--dry-run does not fetch origin.")
		return err
	}
	if dry && !planning && !converting {
		_, err := fmt.Fprintf(call.Out(), "would run game %s\n",
			declared.described.name)
		return err
	}
	here := repo.At(declared.invocation.dir, repo.Exec())
	cfg, err := config.Load(declared.invocation.whose,
		declared.invocation.home, here.Dir())
	if err != nil {
		return olderThanAsked(err, declared.invocation.whose,
			here.Dir(), gameVersion())
	}
	sayWarnings(cfg, os.Stderr)
	err = needGame(cfg, gameVersion(), os.Stderr)
	if err != nil {
		return err
	}
	err = settle(cfg, declared.described.name, os.Stderr)
	if err != nil {
		return err
	}
	if err := hooksKnown(cfg); err != nil {
		return err
	}
	if planning {
		return planPush(here, cfg, call)
	}
	if err := declared.described.do(here, cfg, call); err != nil {
		return err
	}
	// Preview and abort must not run hooks that can write or push.
	previewing := declared.described.name == "ready" ||
		(declared.described.name == "pull" && pullPreview(call))
	aborting := declared.described.name == "merge" && call.On("abort")
	// a release is told by its push, which knows the tag and the dist
	if declared.described.name != "release" && !converting && !previewing && !aborting {
		verb := declared.described.name
		runHooks(hooked{here: here, cfg: cfg, verb: verb}, call.Out())
	}
	return nil
}

// gameTool declares game and every command to pzm.
func gameTool(invocation pzmInvocation) *pzm.Tool {
	tool := pzm.New("game", "builds, checks and releases a project",
		pzm.Build(build), pzm.Built(built), pzm.Who(stampedWho),
		pzm.Sessions(stampedSids))
	for _, described := range pzmVerbs() {
		declared := declaredPzmVerb{
			invocation: invocation, described: described}
		flags := make([]pzm.Flag, count.Nothing, len(described.flags))
		for _, flag := range described.flags {
			flags = append(flags, flag.declare())
		}
		page := pv.Page("# " + described.name + "\n\n" + described.help)
		suffix := strings.ReplaceAll(described.name, "-", "")
		example := "Example_gameTool_" + suffix
		tool.Verb(pv.Name(described.name), pv.NoShort,
			pv.Help(described.help), page, pv.Example(example),
			described.facts, declared.run, flags...)
	}
	return tool
}

// normalizePzmArgs keeps legacy names pzm does not own.
func normalizePzmArgs(args []string) []string {
	out := append([]string{}, args...)
	if len(out) > count.Nothing && out[count.First] == "who" {
		out[count.First] = "history"
	}
	for at, arg := range out {
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") ||
			strings.HasPrefix(arg, "--") {
			continue
		}
		name := strings.TrimPrefix(arg, "-")
		base, value, hasValue := strings.Cut(name, "=")
		if legacyLongFlags[base] {
			out[at] = "--" + base
			if hasValue {
				out[at] += "=" + value
			}
		}
	}
	return bareAgain(out)
}

// bareAgain is the words of a mutants line with a --again that has no
// path, last or before another flag, written --again= so that pzm takes
// it as given and empty. a path that begins with a dash must be written
// --again=PATH.
func bareAgain(words []string) []string {
	if len(words) == count.Nothing || words[count.First] != "mutants" {
		return words
	}
	for at, word := range words {
		last := at == count.Last(len(words))
		if word == "--again" && (last ||
			strings.HasPrefix(words[at+count.One], "-")) {
			words[at] = "--again="
		}
	}
	return words
}

// runPzm runs game through pzm with its input and output given.
func runPzm(
	args []string,
	dir, whose, home string,
	in io.Reader,
	out, errs io.Writer,
) int {
	return runPzmUsing(args, dir, whose, home, out, errs,
		func(tool *pzm.Tool, args []string) int {
			return tool.RunWith(args, in, out, errs)
		})
}

// runPzmMain starts pzm at its real edge, where it discovers the running
// executable and the terminal before dispatching a verb.
func runPzmMain(args []string, dir, whose, home string,
	out, errs io.Writer) int {
	return runPzmUsing(args, dir, whose, home, out, errs,
		func(tool *pzm.Tool, args []string) int {
			return tool.Run(args, out, errs)
		})
}

// runPzmUsing shares argument handling between the real edge and tests
// that give the invocation its own input.
func runPzmUsing(args []string, dir, whose, home string, out, errs io.Writer,
	run func(*pzm.Tool, []string) int) int {
	invocation := pzmInvocation{dir: dir, whose: whose, home: home}
	args = normalizePzmArgs(args)
	tool := gameTool(invocation)
	if len(args) == 1 && (args[0] == "--agent-help" ||
		args[0] == "--agent-help=true" || args[0] == "--help-claude" ||
		args[0] == "--help-claude=true") {
		code := run(tool, []string{"--agent-help"})
		if code != exitOK {
			return code
		}
		if _, err := fmt.Fprint(out, agentBrief); err != nil {
			fmt.Fprintf(errs, "game: writing agent help: %v\n", err)
			return exitUsage
		}
		return exitOK
	}
	return run(tool, args)
}

// valueOr is the flag's value, or fallback when it was not given.
func valueOr(call pzm.Call, name, fallback string) string {
	if call.Given(name) {
		return call.Value(name)
	}
	return fallback
}
