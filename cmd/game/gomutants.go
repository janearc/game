package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/mutants"
	"github.com/janearc/puzzlemouth/pzm"
)

const (
	gameMutantEngine    = "game"
	gomutantsEngine     = "gomutants"
	defaultMutantEngine = gameMutantEngine
	gomutantsVersion    = "v0.7.4"
	gomutantsModulePath = "github.com/gomutants/gomutants"
	gomutantsStopGrace  = 5 * time.Second
)

type gomutantsArgs struct {
	integration, detectEquivalent bool
	mutator, id, since            string
}

// engineOptions keeps flags with different meanings or unsupported semantics
// from quietly changing the run when the engine is switched.
func (told *mutantArgs) engineOptions(call pzm.Call) error {
	switch told.engine {
	case gameMutantEngine:
		for _, flag := range []string{
			"integration", "detect-equivalent", "mutator", "mutant-id",
			"changed-since",
		} {
			if call.Given(flag) {
				return fmt.Errorf("--%s requires --engine gomutants", flag)
			}
		}
		if told.noCache && told.newest {
			return errors.New("--no-cache with --again needs a report path")
		}
	case gomutantsEngine:
		for _, flag := range []string{
			"only", "again", "timeout", "bench", "sample", "within",
			"budget", "seed", "whole",
		} {
			if call.Given(flag) {
				return fmt.Errorf("--%s requires --engine game", flag)
			}
		}
		told.gomutants = gomutantsArgs{
			integration:      call.On("integration"),
			detectEquivalent: call.On("detect-equivalent"),
			mutator:          call.Value("mutator"),
			id:               call.Value("mutant-id"),
			since:            call.Value("changed-since"),
		}
	default:
		return fmt.Errorf("--engine wants game or gomutants, not %q", told.engine)
	}
	return nil
}

// gomutantsScope is one Go module and the packages of it to mutate.
type gomutantsScope struct {
	module   string
	packages []string
}

// gomutantsScopes groups the asked packages by Go module, or takes every
// package of every module when none were asked.
func gomutantsScopes(root string, packages []string) ([]gomutantsScope, error) {
	modules, err := mutants.Modules(root)
	if err != nil {
		return nil, err
	}
	if len(modules) == 0 {
		return nil, errors.New("gomutants: no Go modules in the project")
	}
	byModule := make(map[string][]string)
	for _, dir := range packages {
		if dir == "" {
			return nil, errors.New("--package wants a directory; " +
				"use . for the module root")
		}
		dir = filepath.Clean(dir)
		if !filepath.IsLocal(dir) {
			return nil, fmt.Errorf("--package %q is outside the project", dir)
		}
		module, pkg, err := gomutantsPackage(root, dir, modules)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(byModule[module], pkg) {
			byModule[module] = append(byModule[module], pkg)
		}
	}
	var scopes []gomutantsScope
	for _, module := range modules {
		if len(packages) == 0 {
			scopes = append(scopes, gomutantsScope{module, []string{"./..."}})
		} else if selected := byModule[module]; len(selected) != 0 {
			scopes = append(scopes, gomutantsScope{module, selected})
		}
	}
	return scopes, nil
}

// gomutantsPackage finds the innermost Go module holding the directory and
// says the package path within it.
func gomutantsPackage(root, dir string,
	modules []string) (string, string, error) {
	info, err := os.Stat(filepath.Join(root, dir))
	if err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("--package %q is not a project directory", dir)
	}
	best := ""
	pkg := ""
	for _, module := range modules {
		rel, err := filepath.Rel(module, dir)
		if err == nil && filepath.IsLocal(rel) &&
			(best == "" || best == "." || len(module) > len(best)) {
			best, pkg = module, rel
		}
	}
	if best == "" {
		return "", "", fmt.Errorf("--package %q is outside every Go module", dir)
	}
	if pkg != "." {
		pkg = "./" + filepath.ToSlash(pkg)
	}
	return best, pkg, nil
}

// mutateWithGomutants runs the pinned gomutants engine over each scope,
// holding the mutants lane for the whole run.
func mutateWithGomutants(root string, known laneSet, told mutantArgs,
	out io.Writer) (result error) {
	if told.workers < 1 {
		return errors.New("--workers wants one or more")
	}
	scopes, err := gomutantsScopes(root, told.packages)
	if err != nil {
		return err
	}
	if told.gomutants.id != "" && len(scopes) != 1 {
		return errors.New("--mutant-id needs --package to select " +
			"one Go module")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	cache = filepath.Join(cache, "game", "gomutants", gomutantsVersion)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt,
		syscall.SIGTERM)
	defer stop()
	go stopOnce(ctx, stop)
	held, err := takeLaneIn(ctx, known, mutantsLane,
		lanes.Mutating(root, told.workers, false), os.Stderr)
	if err != nil {
		return err
	}
	defer func() { held.after(result) }()
	tool, err := installGomutants(ctx, cache, out)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(cache, "run-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	return runGomutants(ctx, tool, root, cache, tmp, scopes, told, out)
}

// The upstream command is a main package. Install its pinned module into
// Game's tool cache without changing the module under test or relying on
// PATH for the gomutants version. Install privately, then publish the whole
// binary.
func installGomutants(ctx context.Context, cache string,
	out io.Writer) (string, error) {
	tool := filepath.Join(cache, gomutantsEngine)
	if _, err := os.Stat(tool); err == nil {
		return tool, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(cache, "install-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	fmt.Fprintf(out, "Installing gomutants %s into Game's tool cache\n",
		gomutantsVersion)
	cmd := gomutantsCommand(ctx, tmp, out, "go", "install",
		gomutantsModulePath+"@"+gomutantsVersion)
	cmd.Env = append(cmd.Environ(), "GOBIN="+tmp, "GOWORK=off")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("installing gomutants %s: %w", gomutantsVersion, err)
	}
	if err := os.Rename(filepath.Join(tmp, gomutantsEngine), tool); err != nil {
		return "", err
	}
	return tool, nil
}

// gomutantsModuleReport is the engine's report for one Go module.
type gomutantsModuleReport struct {
	Directory string          `json:"directory"`
	Report    json.RawMessage `json:"report"`
}

// runGomutants runs the engine once in each scope and saves the reports,
// failing if a run fails, a report is unreadable or a mutant survived.
func runGomutants(ctx context.Context, tool, root, cache, tmp string,
	scopes []gomutantsScope, told mutantArgs, out io.Writer,
) error {
	var results []gomutantsModuleReport
	var failed error
	for index, scope := range scopes {
		if err := ctx.Err(); err != nil {
			failed = errors.Join(failed, err)
			break
		}
		moduleDir := filepath.Join(root, scope.module)
		report := filepath.Join(tmp, strconv.Itoa(index)+".json")
		verdictCache := fmt.Sprintf("%x", sha256.Sum256([]byte(moduleDir)))
		if told.noCache {
			verdictCache = "off"
		} else {
			verdictCache = filepath.Join(cache, verdictCache+".json")
		}
		fmt.Fprintf(out, "mutants: gomutants %s in %s\n",
			gomutantsVersion, scope.module)
		cmd := gomutantsCommand(ctx, moduleDir, out, tool,
			gomutantsWords(told, scope.packages, report, verdictCache)...)
		// Each invocation owns one Go module, as Game's mutation scan does.
		cmd.Env = append(cmd.Environ(), "GOWORK=off")
		runErr := cmd.Run()
		contents, readErr := os.ReadFile(report)
		var score struct {
			Module string `json:"go_module"`
			Lived  int    `json:"mutants_lived"`
			Infra  int    `json:"mutants_infra_error"`
		}
		if readErr == nil {
			readErr = json.Unmarshal(contents, &score)
			if readErr == nil && score.Module == "" {
				readErr = errors.New("missing Go module in the gomutants report")
			}
		}
		if readErr == nil {
			results = append(results, gomutantsModuleReport{scope.module, contents})
		}
		switch {
		case runErr != nil:
			failed = errors.Join(failed, fmt.Errorf("gomutants in %s: %w",
				scope.module, runErr))
		case readErr != nil:
			failed = errors.Join(failed, fmt.Errorf(
				"gomutants report for %s: %w", scope.module, readErr))
		case score.Lived > 0 || score.Infra > 0:
			failed = errors.Join(failed, fmt.Errorf(
				"gomutants in %s: %d survived, %d infrastructure errors",
				scope.module, score.Lived, score.Infra))
		}
	}
	reportErr := writeGomutantsReport(told.report, results, len(scopes) > 1)
	if reportErr == nil && told.report != "" && len(results) > 0 {
		fmt.Fprintf(out, "mutants: saved gomutants report to %s\n", told.report)
	}
	return errors.Join(failed, reportErr)
}

// gomutantsWords is the engine's command line for one scope.
func gomutantsWords(told mutantArgs, packages []string,
	report, cache string) []string {
	words := []string{"--workers", strconv.Itoa(told.workers),
		"--output", report, "--cache", cache}
	mode := told.gomutants
	if mode.integration {
		words = append(words, "--integration")
	}
	if mode.detectEquivalent {
		words = append(words, "--detect-equivalent")
	}
	for _, opt := range []struct{ flag, value string }{
		{"--only", mode.mutator}, {"--run-mutant-id", mode.id},
		{"--changed-since", mode.since},
	} {
		if opt.value != "" {
			words = append(words, opt.flag, opt.value)
		}
	}
	return append(words, packages...)
}

// gomutantsCommand builds the engine command, which stops with an
// interrupt and gets a short grace before it is killed.
func gomutantsCommand(ctx context.Context, dir string, out io.Writer,
	tool string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = gomutantsStopGrace
	return cmd
}

// writeGomutantsReport saves the reports to path, as one report or, for
// several modules, as a list of them.
func writeGomutantsReport(path string, results []gomutantsModuleReport,
	multiple bool) error {
	if path == "" || len(results) == 0 {
		return nil
	}
	contents := []byte(results[0].Report)
	if multiple {
		var err error
		contents, err = json.MarshalIndent(struct {
			Modules []gomutantsModuleReport `json:"modules"`
		}{results}, "", "  ")
		if err != nil {
			return err
		}
		contents = append(contents, '\n')
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".game-gomutants-*")
	if err != nil {
		return fmt.Errorf("--report: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(contents)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return fmt.Errorf("--report: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("--report: %w", err)
	}
	return nil
}
