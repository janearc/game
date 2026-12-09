// Package config reads game's settings.
//
// there are two files. the dotfile in your home directory is read first, then
// .game in the repository, which is read second and wins.
//
// each line is "key value" or "key = value". # starts a comment and ~ is
// home. a "project NAME" line opens a block of indented lines.
//
// a `var NAME VALUE` line makes $NAME, or ${NAME}, in the values of the
// same file; so do the author, name, license and words lines. $$ is a
// dollar. a hook line, `hook VERB :: COMMAND`, is the dotfile's only, and
// game leaves the variables in its command to the shell it runs it in.
//
// pzm reads the grammar into the file type declared in file.go: keys are
// lowercase, a block's lines are indented with tabs, spaces or both,
// and a command follows " :: ". this package settles what lines mean.
//
// a gomaxprocs line, `gomaxprocs N`, may be in the dotfile or a .game: it
// holds what game starts to N processors. a .game's wins over the
// dotfile's, as every line .game says does.
//
// a lane line, `lane operator 2`, is the dotfile's only: a queue of the
// machine's lanes beside game's own, and the most lanes it opens if the
// line says. a line that names one of game's own lanes gives it that most.
//
// a timeout line, `timeout 30m`, is how long a project's tests may take.
// game gives it to every go test it starts as -timeout=30m. the value is
// a go duration above zero. without the line go's own ten minutes stand.
//
// the sweep's word list comes from the dotfile only. lint lines in the
// repository replace the dotfile's. a line that cannot stand is an error
// naming the file, line and key, as file:line: key: why; a file with
// several says them all.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/modfile"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
)

// Config is every setting game knows. Load reads it from your dotfile
// and the repository's .game; each setting is asked for by a method.
type Config struct {
	// your name: sweep and release refuse it in what ships, stick
	// claims with it, hooks get it as $author
	author   string
	words    string             // the sweep's word list, one per line
	name     string             // the project, from .game's name line
	scope    string             // where the person stood, see Scoped
	projects map[string]Project // yours, one block per project
	// named is the project's name. Load sets it, and namedBy says where it
	// came from.
	named   string
	namedBy string
	// dotfile is the path of the config that was read.
	dotfile string
	exclude []string // path prefixes the sweep leaves alone
	// omit is files and directories left out of every release. exclude
	// only limits what the sweep scans.
	omit []string
	// sweepAllow is, per file, the kinds of sweep hit the repository means
	// to carry. other kinds in the same file are still found.
	sweepAllow map[string][]string
	// license is a path to the one license every release carries. Its
	// provenance determines whether a release reads it from HEAD.
	license            string
	licenseFromProject bool
	// the lint, as described; none described is no lint
	lint    []Rule
	targets []Target // builds described beyond go's own, by name
	// things to run, described the same way: run NAME DIR :: CMD
	runs []Target
	// settings the repository needs, declared in .game
	needs []Need
	// settings the repository takes when they are set and goes without
	// when they are not, declared in .game
	wants []Want
	// minGame is the least game wanted, from the dotfile or .game, the
	// .game's winning; asksGame is whether either said, and askedBy
	// which file's line stands.
	minGame  Version
	asksGame bool
	askedBy  string
	stack    []Member // a stack's members, name and ref, in order
	// includes is the stacks this one includes, name and ref, in order.
	// their members are this stack's, laid after its own.
	includes []Member
	// patches is the directories, in the repository, where the stack keeps
	// members' patches beside patches/: NAME under each, from .game only
	patches []string
	// gpu is the package patterns whose tests drive the GPU, from .game
	// only
	gpu []string
	// theirs is the members marked theirs: someone else's code, whose
	// addresses, urls, uuids and paths a release does not hold against it
	theirs []string
	// your values, from the dotfile only
	set map[string]string
	// rapidChecks is how many checks a property test runs under game
	// check. zero keeps the library's own default.
	rapidChecks int
	// gomaxprocs is the most processors what game starts may use, from
	// the dotfile or .game, the .game's winning. zero means neither said.
	gomaxprocs int
	// timeout is how long the project's tests may take, given to go
	// test as -timeout. zero means no line: go's own limit stands.
	timeout time.Duration
	// lanes are the dotfile's lane lines, in the order said
	lanes []Lane
	// floor is the builder's coverage floor, from the dotfile; own is the
	// project's, from .game, never below floor. coverAllow is the files
	// the project leaves out of the floor, with why.
	floor, own floorLine
	coverAllow map[string]string
	// vars are the dotfile's vars as `NAME=VALUE`, in the order said. a
	// hook's command is given them. a repository's never come here, so
	// it cannot change what your command means.
	vars []string
	// hooks are the commands to run after a verb, from the dotfile only
	hooks []Hook
	// warnings are what reading the repository's .game5 read past
	warnings []Warning
}

// Hook is a command the dotfile has game run after a verb has succeeded:
//
//	hook release :: say-so "released $name $release"
//
// game does not read the command's variables. the shell does, from the
// environment game gives it.
type Hook struct {
	verb    string
	command string
	where   string
}

// Verb is the verb the hook runs after.
func (hook Hook) Verb() string { return hook.verb }

// Command is the command the shell is given, as the dotfile says it.
func (hook Hook) Command() string { return hook.command }

// Where is the file and line the hook was said on, as file:line.
func (hook Hook) Where() string { return hook.where }

// Hooks are the commands to run after a verb, in the order they were said.
func (cfg Config) Hooks() []Hook { return slices.Clone(cfg.hooks) }

// VarEnv is the dotfile's vars as `NAME=VALUE`, for the environment a hook
// runs in.
func (cfg Config) VarEnv() []string { return slices.Clone(cfg.vars) }

// Author is your name: sweep and release refuse it in what ships, stick
// claims a repository with it and needs it, and hooks get it as $author.
func (cfg Config) Author() string { return cfg.author }

// Words is the path of the sweep's word list, one word per line.
func (cfg Config) Words() string { return cfg.words }

// Named is the project's name as Load settled it.
func (cfg Config) Named() string { return cfg.named }

// Dotfile is the path of the config that was read.
func (cfg Config) Dotfile() string { return cfg.dotfile }

// Exclude is the path prefixes the sweep leaves alone.
func (cfg Config) Exclude() []string { return slices.Clone(cfg.exclude) }

// Omit is the files and directories left out of every release.
func (cfg Config) Omit() []string {
	if project, ok := cfg.Mine(); ok && project.quiet {
		return slices.Concat(cfg.omit, []string{".game", ".mutants"})
	}
	return slices.Clone(cfg.omit)
}

// ExcludeExact is the individual files a quiet project does not sweep.
func (cfg Config) ExcludeExact() []string {
	if project, ok := cfg.Mine(); ok && project.quiet {
		return []string{".game", ".mutants"}
	}
	return nil
}

// SweepAllow is, per file, the kinds of sweep hit the repository means
// to carry.
func (cfg Config) SweepAllow() map[string][]string {
	if cfg.sweepAllow == nil {
		return nil
	}
	out := make(map[string][]string, len(cfg.sweepAllow))
	for name, kinds := range cfg.sweepAllow {
		out[name] = slices.Clone(kinds)
	}
	return out
}

// License is the path of the one license every release carries.
func (cfg Config) License() string { return cfg.license }

// ProjectLicense says whether the repository supplied the license path.
func (cfg Config) ProjectLicense() bool { return cfg.licenseFromProject }

// Lint is the lint as described; none described is no lint.
func (cfg Config) Lint() []Rule { return slices.Clone(cfg.lint) }

// Targets is the builds described beyond go's own, by name.
func (cfg Config) Targets() []Target { return slices.Clone(cfg.targets) }

// Runs is the things to run, described as targets are.
func (cfg Config) Runs() []Target { return slices.Clone(cfg.runs) }

// Needs is the settings the repository declares it needs.
func (cfg Config) Needs() []Need { return slices.Clone(cfg.needs) }

// Wants is the settings the repository declares it takes when they are
// set.
func (cfg Config) Wants() []Want { return slices.Clone(cfg.wants) }

// Stack is a stack's members, name and ref, in order.
func (cfg Config) Stack() []Member { return slices.Clone(cfg.stack) }

// Includes is the stacks this one includes, name and ref, in order. Each
// is a stack of its own, whose members are this stack's.
func (cfg Config) Includes() []Member { return slices.Clone(cfg.includes) }

// Stacked is the config with its stack and its theirs replaced and no
// includes: the stack with each include's members laid in it.
func (cfg Config) Stacked(members []Member, theirs []string) Config {
	cfg.stack, cfg.includes = slices.Clone(members), nil
	cfg.theirs = slices.Clone(theirs)
	return cfg
}

// Member is one member of a stack as .game names it: the repository
// and the tag or branch to take.
type Member struct {
	name string
	ref  string
}

// NewMember is a member of this name, to be taken at this ref.
func NewMember(name, ref string) Member {
	return Member{name: name, ref: ref}
}

// Name is the member's name, which is the directory it is laid in.
func (member Member) Name() string { return member.name }

// Ref is the tag or branch to take.
func (member Member) Ref() string { return member.ref }

// Patches is the directories where the stack keeps members' patches
// beside patches/.
func (cfg Config) Patches() []string { return slices.Clone(cfg.patches) }

// GPU is the package patterns, inside the repository, whose tests drive
// the GPU. A test run that reaches one holds a gpu lane.
func (cfg Config) GPU() []string { return slices.Clone(cfg.gpu) }

// Theirs is the members marked theirs.
func (cfg Config) Theirs() []string { return slices.Clone(cfg.theirs) }

// Set is your values, from the dotfile only.
func (cfg Config) Set() map[string]string { return maps.Clone(cfg.set) }

// RapidChecks is how many checks a property test runs under game
// check; zero keeps the library's own default.
func (cfg Config) RapidChecks() int { return cfg.rapidChecks }

// Gomaxprocs is the most processors game lets what it starts use, from
// the dotfile; zero means the dotfile did not say.
func (cfg Config) Gomaxprocs() int { return cfg.gomaxprocs }

// Timeout is how long the project's tests may take, as go test's
// -timeout; zero means no line said, and go's own limit stands.
func (cfg Config) Timeout() time.Duration { return cfg.timeout }

// Lane is one lane line of the dotfile: the name of a queue of the
// machine's lanes, and the most lanes it opens, zero when the line does
// not say.
//
//	lane operator 2
type Lane struct {
	name string
	most int
}

// Name is the queue's name, which is its folder under game/lanes.
func (lane Lane) Name() string { return lane.name }

// Most is the most lanes the queue opens, or zero when the line does not
// say and the queue keeps its own.
func (lane Lane) Most() int { return lane.most }

// Lanes is the dotfile's lane lines, in the order said.
func (cfg Config) Lanes() []Lane { return slices.Clone(cfg.lanes) }

// Project is one project's block in your dotfile: its remotes and the
// values it is given.
//
// The project is the unit because one machine builds several, and a key
// that has to name its project on every line is a key that will
// eventually disagree with itself. A block is opened by its name and
// holds the lines indented under it:
//
//	project game
//		road ~/roots/game-road.git
//		dist git@github.com:ada/game.git
//		set CONTACT ada@example.com
//
// The repository says which block is its own, with name in .game, and
// nothing in the repository ever holds a remote or a value.
//
// A block may say several roads and several dists. game never chooses
// among them: a verb that needs one asks which.
type Project struct {
	// roads are the dirty remotes: game push. a local road takes every
	// commit; a remote road takes only main and rc branches.
	roads []string

	// dists are the clean remotes, which only game release push sends to.
	dists []string

	// defaultRoad and defaultDist are the ones marked default, or empty.
	defaultRoad, defaultDist string

	// set is the values this project is given, over the dotfile's.
	set   map[string]string
	quiet bool
}

// DefaultRoad is the road marked default, or empty. a verb that needs one
// road and is not told which uses it.
func (project Project) DefaultRoad() string { return project.defaultRoad }

// DefaultDist is the dist marked default, or empty.
func (project Project) DefaultDist() string { return project.defaultDist }

// Roads are the dirty remotes, in the order the block says them. a local
// road takes every commit; a remote road takes only main and rc branches.
func (project Project) Roads() []string { return slices.Clone(project.roads) }

// Dists are the clean remotes, which only a release push sends to, in the
// order the block says them.
func (project Project) Dists() []string { return slices.Clone(project.dists) }

// Need is a setting a repository declares it needs, and why. if you
// haven't set it, game tells you what to set before anything runs. the
// value lives in your dotfile, never in the repository.
//
//	needs CONTACT a name and email the data providers can reach
type Need struct {
	name string
	why  string
}

// Name is the setting needed.
func (need Need) Name() string { return need.name }

// Why is why the repository needs it.
func (need Need) Why() string { return need.why }

// Want is a setting a repository takes when you have set it, and why.
// game passes it to runs and targets as it passes a need. unset, nothing
// is passed and nothing is refused: the repository has its own default.
//
//	wants SLAYER_SHELF where the shelf is, when not shelf/ in the tree
type Want struct {
	name string
	why  string
}

// Name is the setting wanted.
func (want Want) Name() string { return want.name }

// Why is why the repository wants it.
func (want Want) Why() string { return want.why }

// Target is a build, or a run, described in the config: a name, the
// directory each step runs in, and the steps in order, one per line:
//
//	target vt ~/src/ghostty :: ~/.local/zig/0.15.2/zig build -Demit-lib-vt
//	target vt ~/src/ghostty :: cp zig-out/lib/libghostty-vt.a ../bin/
//
// game build NAME runs the steps in order, each in its own directory,
// under nice so the rest of the machine keeps its share, with the
// output kept in bin/NAME.log.
type Target struct {
	name  string
	steps []Step
}

// Name is the target's name.
func (target Target) Name() string { return target.name }

// Steps is the target's steps, in order.
func (target Target) Steps() []Step { return slices.Clone(target.steps) }

// Step is one line of a target: where it runs, and what.
type Step struct {
	dir  string
	args []string
}

// Dir is where the step runs.
func (step Step) Dir() string { return step.dir }

// Args is what the step runs: the program and its arguments.
func (step Step) Args() []string { return slices.Clone(step.args) }

// Rule is one line of lint: a name and its arguments. game knows a
// fixed set of names; what they are set to is whoever's lint this is.
//
//	lint width 80          prose (docs, comments) no wider; code counted
//	lint rows 25           a readme no taller
//	lint paragraph 4       no paragraph of prose longer, docs or comments
//	lint comments          every function commented on the line above
//	lint print             no fmt.Print outside package main
//	lint exclaim           no exclamation marks in docs
//	lint shout             capitals of five or more in comments, counted
//	lint abbreviations A B the capitals a project may write; lines add up
//	lint harden            privilege and unsafe file handling reported;
//	                       release and verify refuse a harden finding
//	lint words a b c       words banned from code and docs
//	lint allow FILE name   that one file is not held to that one rule
//	lint skip PATH         lint reads nothing under PATH, a file or a
//	                       directory: vendored code, someone else's.
//	                       release, build and tests still take it
type Rule struct {
	name string
	args []string
}

// Ruled is one rule of lint by its name and arguments, as a lint line
// describes it.
func Ruled(name string, args ...string) Rule {
	return Rule{name: name, args: args}
}

// Name is the rule's name.
func (rule Rule) Name() string { return rule.name }

// isRule is whether a lint line holds files to something: every one but
// an allowance, which only lets a file off a rule, and a skip, which
// only takes a path out of the lint.
func isRule(rule Rule) bool {
	return rule.name != "allow" && rule.name != "skip"
}

// perPath is whether a lint line is kept once for each path it names, as
// an allowance and a skip are, rather than once for its name.
func perPath(rule Rule) bool {
	return !isRule(rule) && count.Positive(len(rule.args))
}

// Args is the rule's arguments.
func (rule Rule) Args() []string { return slices.Clone(rule.args) }

// the places a line's words are read at, defined by the lines that
// take them: the first word, the second and the third.
const (
	first  = 0 // defined by go: a list begins at nothing
	second = 1 // defined: one past the first
	third  = 2 // defined: one past the second
)

// numeric is the lint rules that take a number. the smaller is stricter.
var numeric = map[string]bool{
	"width": true, "rows": true, "paragraph": true, "commas": true,
}

// Strictest combines lint rules into the strictest set. numbers are
// the smallest from any member. word lists are merged. rules without
// arguments are on if any member has them. allowances are merged per
// file.
//
// a tab is the widest from any member: it leaves a line less room.
func Strictest(sets ...[]Rule) []Rule {
	var order []string
	held := map[string]Rule{}
	for _, set := range sets {
		for _, rule := range set {
			key := rule.name
			if perPath(rule) {
				key = rule.name + " " + rule.args[first]
			}
			was, seen := held[key]
			if !seen {
				order = append(order, key)
				held[key] = rule
				continue
			}
			switch {
			case numeric[rule.name]:
				if less(rule.args, was.args) {
					held[key] = rule
				}
			case rule.name == "tab":
				if less(was.args, rule.args) {
					held[key] = rule
				}
			case rule.name == "words", rule.name == "abbreviations":
				held[key] = Rule{
					name: rule.name,
					args: union(was.args, rule.args),
				}
			case rule.name == "allow":
				file := rule.args[first]
				lints := union(was.args[second:],
					rule.args[second:])
				held[key] = Rule{
					name: rule.name,
					args: append([]string{file}, lints...),
				}
			}
		}
	}
	out := make([]Rule, count.Nothing, len(order))
	for _, name := range order {
		out = append(out, held[name])
	}
	return out
}

// less checks if one rule's number is smaller than another's. it is false
// when either has no number.
func less(one, other []string) bool {
	if count.None(len(one)) || count.None(len(other)) {
		return false
	}
	x, err := strconv.Atoi(one[first])
	if err != nil {
		return false
	}
	y, err := strconv.Atoi(other[first])
	if err != nil {
		return false
	}
	return x < y
}

// allowWords is the fewest words a lint allow line has: allow, the
// file and one lint, as the line is defined.
const allowWords = 3

// allowance is one "lint allow FILE name..." line. it needs a file and at
// least one lint.
func allowance(at line, words []string) (*Rule, error) {
	if len(words) < allowWords {
		return nil, at.errorf(
			"lint allow wants a file and a lint, as in " +
				"\"lint allow OPERATION.md paragraph\"",
		)
	}
	for _, name := range words[third:] {
		if !slices.Contains(rules, name) {
			return nil, at.errorf(
				"unknown lint %q; the lints are %s",
				name,
				strings.Join(rules, ", "),
			)
		}
	}
	return &Rule{name: "allow", args: words[second:]}, nil
}

// skipWords is the words a lint skip line has: skip and the path, as the
// line is defined.
const skipWords = 2

// skipping is one "lint skip PATH" line. it needs one path inside the
// repository and not the repository itself; it is kept cleaned, with
// slashes.
func skipping(at line, words []string) (*Rule, error) {
	wrong := at.errorf("lint skip wants one path inside the " +
		"repository, as \"lint skip third_party/gogpu\"")
	if len(words) != skipWords {
		return nil, wrong
	}
	path := filepath.Clean(words[second])
	if !filepath.IsLocal(path) || path == "." {
		return nil, wrong
	}
	return &Rule{name: "skip", args: []string{filepath.ToSlash(path)}},
		nil
}

// union is every word from both lists, once, in first seen order.
func union(one, other []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{one, other} {
		for _, word := range list {
			if !seen[word] {
				seen[word] = true
				out = append(out, word)
			}
		}
	}
	return out
}

// sweepKinds are the kinds of sweep hit a .game may declare it carries.
var sweepKinds = []string{
	"paths", "sessions", "uuids", "emails", "author", "word",
}

// rules is the lint names game knows.
var rules = []string{
	"width",
	"tab",
	"rows",
	"paragraph",
	"comments",
	"print",
	"exclaim",
	"shout",
	"abbreviations",
	"words",
	"chain",
	"commas",
	"opener",
	"history",
	"harden",
}

// defaults is a config for a repository with no files at all.
func defaults(home, repo string) Config {
	return Config{
		words: filepath.Join(home, ".config", "game", "sweep.words"),
	}
}

// Load reads the defaults, then the dotfile under whose, then the
// repository's .game, then its .game5 directory. a missing file is skipped
// and a malformed one is an error; what .game5 reads past is in Warnings.
//
// ~ expands against home, which is not always whose.
//
// lint rules in the repository replace the dotfile's. the dotfile's rules
// are used when the repository has none; an allowance is no rule, so a
// .game that only allows keeps the dotfile's rules, its allowances beside
// them.
func Load(whose, home, repo string) (Config, error) {
	cfg := defaults(home, repo)
	dotfile := filepath.Join(whose, ".config", "game", "config")
	if err := cfg.fold(dotfile, home, true); err != nil {
		return cfg, err
	}
	mine := cfg.lint
	cfg.lint = nil
	if err := cfg.fold(
		filepath.Join(repo, ".game"), home, false,
	); err != nil {
		return cfg, err
	}
	if err := cfg.foldGame5(repo, home); err != nil {
		return cfg, err
	}
	if err := cfg.patchesBesideMembers(); err != nil {
		return cfg, err
	}
	if !slices.ContainsFunc(cfg.lint, isRule) {
		cfg.lint = slices.Concat(mine, cfg.lint)
	}
	cfg.dotfile = dotfile
	cfg.named, cfg.namedBy = named(cfg.name, repo)
	cfg.applyProjectSettings(cfg.named)
	return cfg, nil
}

// ReadProjectSettings reads the builder's configured values for one project.
// Repository files and hooks are outside this operation.
func ReadProjectSettings(whose, home,
	project string) (map[string]string, error) {
	if whose == "" {
		return nil, nil
	}
	cfg := defaults(home, "")
	path := filepath.Join(whose, ".config", "game", "config")
	if err := cfg.fold(path, home, true); err != nil {
		return nil, err
	}
	cfg.applyProjectSettings(project)
	return cfg.set, nil
}

// applyProjectSettings lays the named project's block of settings over
// the ones already set, the block's winning where both say a name.
func (cfg *Config) applyProjectSettings(project string) {
	for name, value := range cfg.projects[project].set {
		if cfg.set == nil {
			cfg.set = map[string]string{}
		}
		cfg.set[name] = value
	}
}

// Mine is the block for the project the repository says it is, and whether
// there is one. a project with no block is a local build.
func (cfg Config) Mine() (Project, bool) {
	project, held := cfg.projects[cfg.named]
	return project, held
}

// named returns the tree's name and where it came from. the name line in
// .game wins, then the last element of go.mod's module path, then the
// directory name.
func named(fromGame, repo string) (name, by string) {
	if fromGame != "" {
		return fromGame, "the name line in .game"
	}
	if mod := Module(repo); mod != "" {
		return last(mod), "go.mod's module " + mod
	}
	return filepath.Base(repo), "the directory's name"
}

// Module is the path a tree's go.mod declares, or empty without one.
func Module(repo string) string {
	body, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	if err != nil {
		return ""
	}
	return modfile.ModulePath(body)
}

// last is the project name from a module path. example/v2 is example.
func last(mod string) string {
	parts := strings.Split(strings.Trim(mod, "/"), "/")
	name := parts[count.Last(len(parts))]
	if digits, versioned := strings.CutPrefix(name, "v"); versioned &&
		len(parts) > count.One && digits != "" {
		if _, err := strconv.Atoi(digits); err == nil {
			last := count.Last(len(parts))
			name = parts[count.Last(last)]
		}
	}
	return name
}

// NoBlock is the refusal when a tree has no block. it shows the name
// looked for, where it came from, which file was read, and the blocks
// that file does have.
func (cfg Config) NoBlock() error {
	blocks := make([]string, count.Nothing, len(cfg.projects))
	for name := range cfg.projects {
		blocks = append(blocks, name)
	}
	sort.Strings(blocks)
	has := "it has no project blocks at all"
	if count.Positive(len(blocks)) {
		has = "its project blocks are " + strings.Join(blocks, ", ")
	}
	return fmt.Errorf(
		"no project block for %s in %s; the name is from %s, and %s. "+
			"open a \"project %s\" block there to give it a road "+
			"and a dist",
		cfg.named, cfg.dotfile, cfg.namedBy, has, cfg.named,
	)
}

// Remotes maps each project's name to its dists when clean is true, and to
// its roads otherwise, in the order the block says them. projects with
// none are left out.
func (cfg Config) Remotes(clean bool) map[string][]string {
	out := map[string][]string{}
	for name, project := range cfg.projects {
		urls := project.roads
		if clean {
			urls = project.dists
		}
		if count.Positive(len(urls)) {
			out[name] = slices.Clone(urls)
		}
	}
	return out
}

// fold reads a file into the config. words means this is your dotfile,
// which sets the word list and values. only a repository declares needs.
func (cfg *Config) fold(path, home string, words bool) error {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer file.Close()
	return cfg.Parse(file, path, home, words)
}

// a line is one setting as it was read, with its file and number, its
// key, the project block it is in, whether this is the dotfile, the home
// for ~, and the tail after " :: " for the keys that take one.
type line struct {
	path  string
	at    int
	key   string
	open  string
	words bool
	home  string
	tail  string
}

// errorf is an error at this line, named file:line: key: first, as pzm
// names the lines it refuses.
func (at line) errorf(format string, args ...any) error {
	return fmt.Errorf(
		"%s:%d: %s: "+format,
		append([]any{at.path, at.at, at.key}, args...)...,
	)
}

// a setter reads one key's value into the config.
type setter func(cfg *Config, at line, key, val string) error

// Parse reads settings from a reader; path names it in errors. pzm reads
// the file's grammar; what the lines mean is settled here, and every line
// that cannot stand is named with the rest.
func (cfg *Config) Parse(
	from io.Reader,
	path, home string,
	words bool,
) error {
	raw, err := io.ReadAll(from)
	if err != nil {
		return err
	}
	var got file
	if err := schema.Read(path, raw, &got); err != nil {
		return err
	}
	read := reading{
		cfg: cfg, path: path, home: home, words: words,
		scope: newScope(path, got),
	}
	read.fold(got)
	read.refused = append(read.refused, read.scope.refused...)
	slices.SortStableFunc(read.refused, func(one, other refusal) int {
		return cmp.Compare(one.at, other.at)
	})
	var all []error
	for _, one := range read.refused {
		all = append(all, one.err)
	}
	return errors.Join(all...)
}

// reading is one file being folded into a config, and the lines it
// refused.
type reading struct {
	cfg     *Config
	path    string
	home    string
	words   bool
	scope   *scope
	refused []refusal
}

// refusal is why one line was refused, and where it was.
type refusal struct {
	at  int
	err error
}

// fold reads every line of the file into the config.
func (read *reading) fold(got file) {
	read.vars(got.Var)
	read.one("author", got.Author, "", setAuthor)
	read.one("license", got.License, "", setLicense)
	read.one("words", got.Words, "", setWords)
	read.one("name", got.Name, "", setName)
	read.one("game", got.Game, "", setGame)
	read.each("road", got.Road, "", setRemote)
	read.each("dist", got.Dist, "", setRemote)
	read.each("public", got.Public, "", setPublic)
	read.each("exclude", got.Exclude, "", setExclude)
	read.each("omit", got.Omit, "", setOmit)
	read.each("stack", got.Stack, "", setStack)
	read.each("include", got.Include, "", setInclude)
	read.each("patches", got.Patches, "", setPatches)
	read.each("needs", got.Needs, "", setNeeds)
	read.each("wants", got.Wants, "", setWants)
	read.each("set", got.Set, "", setValue)
	read.each("target", got.Target, "", setTarget)
	read.each("run", got.Run, "", setTarget)
	read.each("sweep", got.Sweep, "", setSweep)
	read.each("lint", got.Lint, "", setLint)
	read.one("rapid", got.Rapid, "", setRapid)
	read.each("cover", got.Cover, "", setCover)
	read.each("gpu", got.GPU, "", setGPU)
	read.each("hook", got.Hook, "", setHook)
	read.one("gomaxprocs", got.Gomaxprocs, "", setGomaxprocs)
	read.one("timeout", got.Timeout, "", setTimeout)
	read.each("lane", got.Lane, "", setLane)
	for _, block := range got.Project {
		read.project(block)
	}
}

// vars reads the file's var lines, every one before any value is used. the
// dotfile's are kept for the environment of a hook.
func (read *reading) vars(lines []spoken) {
	read.scope.settle(lines)
	if !read.words {
		return
	}
	for _, said := range lines {
		name, _, _ := strings.Cut(said.Value, " ")
		got, resolved := read.scope.done[name]
		if resolved && read.scope.names[name].at == said.At {
			read.cfg.vars = append(read.cfg.vars, name+"="+got)
		}
	}
}

// expanded is a line's value with its variables read, and whether they
// could be. a refusal is recorded where they could not.
func (read *reading) expanded(key string, said spoken) (string, bool) {
	where := site{at: said.At, key: key}
	if named, held := read.scope.names[key]; held && named.at == said.At {
		return read.scope.value(key, where, nil)
	}
	return read.scope.text(said.Value, where, nil)
}

// each reads every line of a key that may be said more than once.
func (read *reading) each(
	key string, lines []spoken, open string, set setter,
) {
	for _, line := range lines {
		read.one(key, line, open, set)
	}
}

// one reads a line, if the key was said, to its setter. the value has its
// leading ~ turned into the home.
func (read *reading) one(key string, said spoken, open string, set setter) {
	if said.At == 0 {
		return
	}
	at := line{
		path: read.path, at: said.At, key: key, open: open,
		words: read.words, home: read.home, tail: said.Tail,
	}
	text, ok := read.expanded(key, said)
	if !ok {
		return
	}
	value := expand(text, read.home)
	if err := set(read.cfg, at, key, value); err != nil {
		read.refused = append(read.refused, refusal{said.At, err})
	}
}

// project reads a project's block: the dotfile's only. a repository says
// which block is its own with name.
func (read *reading) project(block project) {
	at := line{
		path: read.path, at: block.Name.At, key: "project",
		words: read.words, home: read.home,
	}
	text, ok := read.expanded("project", block.Name)
	if !ok {
		return
	}
	name, option, hasOption := strings.Cut(expand(text, read.home), " ")
	if hasOption && option != "quiet" {
		read.refused = append(read.refused, refusal{
			at.at,
			at.errorf("project's only option is quiet, not %q", option),
		})
		return
	}
	if err := read.cfg.openProject(at, name); err != nil {
		read.refused = append(read.refused, refusal{at.at, err})
		return
	}
	if hasOption {
		project := read.cfg.projects[name]
		project.quiet = true
		read.cfg.projects[name] = project
	}
	read.each("road", block.Road, name, setRemote)
	read.each("dist", block.Dist, name, setRemote)
	read.each("set", block.Set, name, setValue)
}

// openProject starts a project's block, in the dotfile only.
func (cfg *Config) openProject(at line, name string) error {
	if !at.words {
		return at.errorf(
			"a project block is the " +
				"builder's; a repository " +
				"says which one is its own " +
				"with name",
		)
	}
	if name == "" {
		return at.errorf("project wants \"project NAME\"")
	}
	if cfg.projects == nil {
		cfg.projects = map[string]Project{}
	}
	if _, held := cfg.projects[name]; !held {
		cfg.projects[name] = Project{}
	}
	return nil
}

// setAuthor is the author line.
func setAuthor(cfg *Config, _ line, _, val string) error {
	cfg.author = val
	return nil
}

// setLicense is the license line.
func setLicense(cfg *Config, at line, _, val string) error {
	cfg.license = val
	cfg.licenseFromProject = !at.words
	return nil
}

// setWords is the word list, which only the dotfile sets.
func setWords(cfg *Config, at line, _, val string) error {
	if at.words {
		cfg.words = val
	}
	return nil
}

// setName is the repository's name, which the dotfile may not say.
func setName(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf(
			"name is a " +
				"repository's; the dotfile " +
				"names remotes with road " +
				"and dist",
		)
	}
	cfg.name = val
	return nil
}

// defaultMark is the word after road or dist that makes that remote the
// block's default.
const defaultMark = "default "

// remoteHere refuses a road or a dist that is in the wrong place or says
// nothing: in a repository, outside a block, or empty.
func remoteHere(at line, key, val string) error {
	if !at.words {
		if strings.HasPrefix(val, defaultMark) {
			return at.errorf("the default is yours to choose, in " +
				"~/.config/game/config; a repository never " +
				"holds a remote")
		}
		return at.errorf(
			"%s is the builder's, in "+
				"~/.config/game/config "+
				"under its project; a "+
				"repository never holds a "+
				"remote",
			key,
		)
	}
	if at.open == "" {
		return at.errorf(
			"%s sits inside a project "+
				"block: \"project NAME\", "+
				"then %s indented under it",
			key,
			key,
		)
	}
	if val == "" {
		return at.errorf("%s wants a url", key)
	}
	if val == strings.TrimSpace(defaultMark) {
		return at.errorf("default wants a path after it, as in %s "+
			"default PATH; write ./default for a path named "+
			"default", key)
	}
	return nil
}

// setRemote is a road or a dist, inside a project block in the dotfile.
// `road default PATH` also makes it the block's default road.
func setRemote(cfg *Config, at line, key, val string) error {
	if err := remoteHere(at, key, val); err != nil {
		return err
	}
	path, marked := strings.CutPrefix(val, defaultMark)
	if marked {
		path = expand(strings.TrimSpace(path), at.home)
	} else {
		path = val
	}
	if first, _, cut := strings.Cut(path, " "); cut && first == at.open {
		return at.errorf(
			"the block already names "+
				"%s; %s takes the url alone",
			at.open,
			key,
		)
	}
	held := cfg.projects[at.open]
	if err := held.add(at, key, path, marked); err != nil {
		return err
	}
	cfg.projects[at.open] = held
	return nil
}

// add keeps a road or a dist in the block, in the order said, and makes
// it the block's default when it is marked. a block has one default of
// each.
func (project *Project) add(at line, key, path string, marked bool) error {
	urls, chosen := &project.roads, &project.defaultRoad
	if key == "dist" {
		urls, chosen = &project.dists, &project.defaultDist
	}
	if slices.Contains(*urls, path) {
		return at.errorf("%s is named twice in the block for %s",
			path, at.open)
	}
	if marked && *chosen != "" {
		return at.errorf("a second default %s: %s is already the "+
			"default of the block for %s", key, *chosen, at.open)
	}
	if marked {
		*chosen = path
	}
	*urls = append(*urls, path)
	return nil
}

// setHook is a command to run after a verb, in the dotfile only: it runs
// on your machine, so a repository's say-so is no part of it.
func setHook(cfg *Config, at line, _, val string) error {
	if !at.words {
		return at.errorf("a hook runs commands on your machine, so " +
			"it is yours to write, in ~/.config/game/config; a " +
			"repository's .game may not")
	}
	where := fmt.Sprintf("%s:%d", at.path, at.at)
	cfg.hooks = append(cfg.hooks,
		Hook{verb: val, command: at.tail, where: where})
	return nil
}

// setGomaxprocs is "gomaxprocs N", the most processors what game starts may
// use, from the dotfile or a .game; a .game's wins (both may be said from any
// game file).
func setGomaxprocs(cfg *Config, at line, _, val string) error {
	procs, err := strconv.Atoi(val)
	whole := err == nil && val == strconv.Itoa(procs)
	if !whole || !count.Positive(procs) {
		return at.errorf("gomaxprocs takes a whole number of at " +
			"least 1: gomaxprocs 2")
	}
	cfg.gomaxprocs = procs
	return nil
}

// setTimeout is "timeout 30m", how long the project's tests may
// take, from the dotfile or a .game; a .game's wins. it is a go duration
// above zero, as time.ParseDuration reads it.
func setTimeout(cfg *Config, at line, _, val string) error {
	limit, err := time.ParseDuration(val)
	if err != nil || !count.Positive(int(limit)) {
		return at.errorf("timeout takes a go duration above zero, " +
			"as 90s, 30m or 1h30m: timeout 30m")
	}
	cfg.timeout = limit
	return nil
}

// laneNameMost is the longest a lane's name may be. picked: room for a
// word or two, short enough to read in a column of the lanes.
const laneNameMost = 32

// laneShape is what a lane line wants, said when one cannot stand.
const laneShape = "lane wants a name of up to %d lowercase letters, " +
	"digits and hyphens, not starting with a hyphen, and if it likes " +
	"the most lanes its queue opens, a whole number of at least 1: " +
	"lane operator 2; not %q"

// setLane is "lane NAME" or "lane NAME MOST", a queue of the machine's
// lanes, in the dotfile only: every game the user runs shares the lanes,
// so a repository may not change them. a name is said once.
func setLane(cfg *Config, at line, _, val string) error {
	if !at.words {
		return at.errorf("lanes are the machine's, so they are yours " +
			"to say, in ~/.config/game/config; a repository's .game " +
			"may not")
	}
	name, said, hasMost := strings.Cut(val, " ")
	most, ok := laneMost(said, hasMost)
	if !ok || !laneNamed(name) {
		return at.errorf(laneShape, laneNameMost, val)
	}
	if most > lanes.MostLanes {
		return at.errorf("lane %s asks for %d lanes, and a queue opens "+
			"%d at most", name, most, lanes.MostLanes)
	}
	for _, held := range cfg.lanes {
		if held.name == name {
			return at.errorf("lane %s is said twice", name)
		}
	}
	cfg.lanes = append(cfg.lanes, Lane{name: name, most: most})
	return nil
}

// laneMost is the most a lane line says, zero when it says none, and
// whether what it says is a whole number of at least one.
func laneMost(said string, hasMost bool) (int, bool) {
	if !hasMost {
		return count.Nothing, true
	}
	most, err := strconv.Atoi(said)
	whole := err == nil && said == strconv.Itoa(most)
	return most, whole && count.Positive(most)
}

// laneNamed is whether a name may be a lane's: lowercase letters, digits
// and hyphens, not empty, not too long, and not starting with a hyphen,
// which would read as a flag.
func laneNamed(name string) bool {
	if name == "" || len(name) > laneNameMost ||
		strings.HasPrefix(name, "-") {
		return false
	}
	for _, char := range name {
		lower := char >= 'a' && char <= 'z'
		digit := char >= '0' && char <= '9'
		if !lower && !digit && char != '-' {
			return false
		}
	}
	return true
}

// setPublic is the old word for dist, which says so.
func setPublic(_ *Config, at line, _, _ string) error {
	return at.errorf(
		"\"public\" is now \"dist\": " +
			"the clean remote only game release " +
			"pushes to; the dirty one is " +
			"\"road\"",
	)
}

// setExclude is a path prefix the sweep leaves alone.
func setExclude(cfg *Config, _ line, _, val string) error {
	cfg.exclude = append(cfg.exclude, val)
	return nil
}

// setOmit is a file or directory kept on the road and out of every
// release.
func setOmit(cfg *Config, _ line, _, val string) error {
	cfg.omit = append(cfg.omit, val)
	return nil
}

// setStack is one member of the stack, name and ref, in .game only, and
// theirs after the ref when the member is someone else's code.
func setStack(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf(
			"a stack is a " +
				"repository's; the dotfile " +
				"says where each member " +
				"lives",
		)
	}
	words := strings.Fields(val)
	if len(words) == nameRefAndTheirs && words[third] != "theirs" {
		return at.errorf("stack wants \"stack NAME REF\", or " +
			"\"stack NAME REF theirs\" for someone else's code")
	}
	name, ref := words[first], words[second]
	if err := cfg.refuseName(at, name); err != nil {
		return err
	}
	cfg.stack = append(cfg.stack, Member{name: name, ref: ref})
	if len(words) == nameRefAndTheirs {
		cfg.theirs = append(cfg.theirs, name)
	}
	return nil
}

// refuseName is the refusal of a name a stack line or an include line
// may not give, or nil. a member's name is a directory under bin/stack
// that game removes and clones again, so it may not climb out or be
// hidden; and git reads it as a pathspec, so it holds no glob.
//
// an include's name is a ref under refs/game/include. a name is in the
// stack once, as a member or as an include: members are laid flat under
// their names, so two of one name are one directory.
func (cfg Config) refuseName(at line, name string) error {
	if name == "" || strings.ContainsAny(name, `/\*?[`) ||
		strings.HasPrefix(name, ".") {
		return at.errorf("a stack member's name is one plain "+
			"directory, not %q", name)
	}
	for _, held := range slices.Concat(cfg.stack, cfg.includes) {
		if held.name == name {
			return at.errorf("%s is in the stack already", name)
		}
	}
	return nil
}

// setInclude is a stack this one includes, name and ref, in .game only.
// its members are built as this stack's.
//
// an include is kept apart from the members, so a .game5 that reads its
// folders in another order than the .game says its lines holds the same.
func setInclude(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf("an include is a repository's; the " +
			"dotfile says where each stack lives")
	}
	words := strings.Fields(val)
	if err := cfg.refuseName(at, words[first]); err != nil {
		return err
	}
	cfg.includes = append(cfg.includes,
		Member{name: words[first], ref: words[second]})
	return nil
}

// nameRefAndTheirs is the words of a stack line that marks its member
// someone else's, as the line is defined: NAME REF theirs.
const nameRefAndTheirs = 3

// IsTheirs is whether the stack member of that name is someone else's
// code, marked theirs.
func (cfg Config) IsTheirs(name string) bool {
	return slices.Contains(cfg.theirs, name)
}

// setPatches is a directory in the repository where the stack keeps
// members' patches beside patches/, each in NAME under it. stacks that
// can't put patches in a member's own repository keep them there, as
// carrie keeps charm's in charmbracelet/patches. in .game only.
func setPatches(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf("patches are a repository's; " +
			"say where in its .game")
	}
	words := strings.Fields(val)
	if len(words) != count.One || !filepath.IsLocal(words[first]) {
		return at.errorf("patches wants one directory inside "+
			"the repository, as \"patches charm/patches\"; "+
			"not %q", val)
	}
	dir := filepath.Clean(words[first])
	top, _, _ := strings.Cut(filepath.ToSlash(dir), "/")
	switch {
	case dir == ".":
		return at.errorf("patches names a directory inside the " +
			"repository, not the repository itself")
	case strings.EqualFold(dir, "patches"):
		return at.errorf("patches/ is always read; name only " +
			"the directories beside it")
	case strings.EqualFold(top, "bin"):
		return at.errorf("patches %s is in bin, where game puts what "+
			"it builds and clones", dir)
	case slices.ContainsFunc(cfg.patches, sameFold(dir).is):
		return at.errorf("patches %s is named twice", dir)
	}
	cfg.patches = append(cfg.patches, dir)
	return nil
}

// setGPU is a package pattern inside the repository whose tests drive the
// GPU, as ./gpu or ./gpu/..., in .game only: the project knows which of
// its packages do.
func setGPU(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf("gpu packages are a repository's; " +
			"name them in its .game")
	}
	dir := strings.TrimSuffix(val, "/...")
	if !strings.HasPrefix(val, ".") || !filepath.IsLocal(dir) &&
		dir != "." {
		return at.errorf("gpu wants a package pattern inside the "+
			"repository, as \"gpu ./gpu/...\"; not %q", val)
	}
	cfg.gpu = append(cfg.gpu, val)
	return nil
}

// patchesBesideMembers refuses a patches directory inside a stack
// member's. game lays members under their names, so a place there would
// read the member's own files as the stack's patches. stack lines can
// come after a patches line, so this runs once .game is read.
func (cfg Config) patchesBesideMembers() error {
	for _, dir := range cfg.patches {
		top, _, _ := strings.Cut(filepath.ToSlash(dir), "/")
		for _, member := range cfg.stack {
			if !strings.EqualFold(top, member.name) {
				continue
			}
			return fmt.Errorf(".game: patches %s is inside "+
				"stack member %s, whose own files would be "+
				"read as the stack's patches", dir, member.name)
		}
	}
	return nil
}

// sameFold is whether a name is dir, case folded.
type sameFold string

// is says whether named is the directory, case folded.
func (dir sameFold) is(named string) bool {
	return strings.EqualFold(named, string(dir))
}

// setNeeds is a setting the repository declares it needs, and why.
func setNeeds(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf(
			"needs is a " +
				"repository's declaration; " +
				"the dotfile gives values " +
				"with set",
		)
	}
	name, why, _ := strings.Cut(val, " ")
	cfg.needs = append(cfg.needs, Need{name: name, why: why})
	return nil
}

// setWants is a setting the repository takes when it is set, and why.
func setWants(cfg *Config, at line, _, val string) error {
	if at.words {
		return at.errorf("wants is a repository's declaration; " +
			"the dotfile gives values with set")
	}
	name, why, _ := strings.Cut(val, " ")
	cfg.wants = append(cfg.wants, Want{name: name, why: why})
	return nil
}

// the two names a refusal gives the file that asked for a game.
const (
	askedByDotfile = "your game config"
	askedByGame    = ".game"
)

// setGame is the least game wanted, as `MAJOR.MINOR.PATCH`, from the
// dotfile or a .game; a .game's wins (both may be said from any game
// file), and the file whose line stands is kept.
func setGame(cfg *Config, at line, _, val string) error {
	least, ok := ParseVersion(val)
	if !ok {
		return at.errorf(
			"game wants MAJOR.MINOR.PATCH, "+
				"such as game 0.5.0, and not %q", val,
		)
	}
	cfg.minGame, cfg.asksGame = least, true
	cfg.askedBy = askedByGame
	if at.words {
		cfg.askedBy = askedByDotfile
	}
	return nil
}

// MinGame is the least game the files say they need, and whether either
// said so.
func (cfg Config) MinGame() (Version, bool) {
	return cfg.minGame, cfg.asksGame
}

// AskedBy names the file whose game line MinGame gives: "your game
// config" or ".game".
func (cfg Config) AskedBy() string { return cfg.askedBy }

// GameAsked is the game a file's own top-level game line asks for, and
// whether it has one. it reads no other line, so it still answers for a
// file this game cannot parse, which is how an older game can say it is
// too old and not name the first key it does not know.
func GameAsked(path string) (Version, bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Version{}, false
	}
	for _, text := range strings.Split(string(body), "\n") {
		if text != strings.TrimLeft(text, " \t") {
			continue
		}
		spaced := strings.ReplaceAll(text, "\t", " ")
		key, val, _ := strings.Cut(spaced, " ")
		if key != "game" {
			continue
		}
		val = strings.TrimPrefix(strings.TrimSpace(val), "=")
		if least, ok := ParseVersion(strings.TrimSpace(val)); ok {
			return least, true
		}
	}
	return Version{}, false
}

// setValue sets a value from the dotfile for a project or globally.
func setValue(cfg *Config, at line, _, val string) error {
	if !at.words {
		return at.errorf(
			"a value never lives " +
				"in a repository; set it in " +
				"~/.config/game/config, and " +
				"declare it here with needs or wants",
		)
	}
	name, value, _ := strings.Cut(val, " ")
	if at.open != "" {
		held := cfg.projects[at.open]
		if held.set == nil {
			held.set = map[string]string{}
		}
		held.set[name] = value
		cfg.projects[at.open] = held
		return nil
	}
	if cfg.set == nil {
		cfg.set = map[string]string{}
	}
	cfg.set[name] = value
	return nil
}

// setTarget is one step of a target or a run: the name, the directory
// and, after the double colon, the command. steps of one name gather in
// order.
func setTarget(cfg *Config, at line, key, val string) error {
	// pzm has seen the name, the directory and the command's tail
	name, dir, _ := strings.Cut(val, " ")
	dir = expand(dir, at.home)
	step := strings.Fields(at.tail)
	for i := range step {
		step[i] = expand(step[i], at.home)
	}
	list := &cfg.targets
	if key == "run" {
		list = &cfg.runs
	}
	for i := range *list {
		if (*list)[i].name == name {
			(*list)[i].steps = append(
				(*list)[i].steps,
				Step{dir: dir, args: step},
			)
			return nil
		}
	}
	*list = append(*list, Target{
		name:  name,
		steps: []Step{{dir: dir, args: step}},
	})
	return nil
}

// setSweep is "sweep allow FILE KIND...", the kinds of hit one file is
// meant to carry.
func setSweep(cfg *Config, at line, _, val string) error {
	words := strings.Fields(val)
	if words[first] != "allow" {
		return at.errorf(
			"sweep wants "+
				"allow FILE KIND...; the "+
				"kinds are %s",
			strings.Join(sweepKinds, ", "),
		)
	}
	file, kinds := words[second], words[third:]
	for _, kind := range kinds {
		if !slices.Contains(sweepKinds, kind) {
			return at.errorf(
				"unknown sweep kind "+
					"%q; the kinds are %s",
				kind,
				strings.Join(sweepKinds, ", "),
			)
		}
	}
	if cfg.sweepAllow == nil {
		cfg.sweepAllow = map[string][]string{}
	}
	cfg.sweepAllow[file] = append(cfg.sweepAllow[file], kinds...)
	return nil
}

// setLint is one lint rule, or an allowance.
func setLint(cfg *Config, at line, _, val string) error {
	words := strings.Fields(val)
	if count.None(len(words)) {
		return at.errorf(
			"lint wants a rule; "+
				"the lints are %s",
			strings.Join(rules, ", "),
		)
	}
	name, args := words[first], words[second:]
	if name == "allow" || name == "skip" {
		read := allowance
		if name == "skip" {
			read = skipping
		}
		rule, err := read(at, words)
		if err != nil {
			return err
		}
		cfg.lint = append(cfg.lint, *rule)
		return nil
	}
	if !slices.Contains(rules, name) {
		return at.errorf(
			"unknown lint %q; "+
				"the lints are %s",
			name,
			strings.Join(rules, ", "),
		)
	}
	cfg.lint = append(cfg.lint, Rule{name: name, args: args})
	return nil
}

// setRapid is "rapid checks N", how many checks a property test runs.
func setRapid(cfg *Config, at line, _, val string) error {
	key, said, _ := strings.Cut(val, " ")
	var checks int
	if key == "checks" {
		checks, _ = strconv.Atoi(said)
	}
	if !count.Positive(checks) {
		return at.errorf(
			"rapid takes checks N, how " +
				"many checks a property test " +
				"runs: rapid checks 1000",
		)
	}
	cfg.rapidChecks = checks
	return nil
}

// unquoted is a value with the one pair of quotes around it taken off,
// double or single, when it has them.
func unquoted(val string) string {
	for _, quote := range []string{`"`, `'`} {
		inner, quoted := strings.CutPrefix(val, quote)
		inner, closed := strings.CutSuffix(inner, quote)
		if quoted && closed && len(val) > len(quote) {
			return inner
		}
	}
	return val
}

// expand turns a leading ~ into the home directory.
func expand(val, home string) string {
	if val == "~" {
		return home
	}
	if under, ok := strings.CutPrefix(val, "~/"); ok {
		return filepath.Join(home, under)
	}
	return val
}

// Missing lists every need not set, with reason. build can refuse early.
func (cfg Config) Missing() []Need {
	var out []Need
	for _, need := range cfg.needs {
		if _, ok := cfg.set[need.name]; !ok {
			out = append(out, need)
		}
	}
	return out
}

// Env is the declared settings as NAME=value: what the repository needs
// and what it wants, each that is set, once. only what the repo declared.
func (cfg Config) Env() []string {
	var names []string
	for _, need := range cfg.needs {
		names = append(names, need.name)
	}
	for _, want := range cfg.wants {
		names = append(names, want.name)
	}
	var out []string
	for at, name := range names {
		value, ok := cfg.set[name]
		if ok && !slices.Contains(names[:at], name) {
			out = append(out, name+"="+value)
		}
	}
	return out
}

// Whose returns GAME_HOME if set, else the shell's HOME.
func Whose() string {
	if at := os.Getenv("GAME_HOME"); at != "" {
		return at
	}
	return os.Getenv("HOME")
}
