package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/ultraviolet/screen"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/libtheme-css/colourway"
	"github.com/janearc/libtheme-css/css"
	"github.com/janearc/libtheme-css/spaces/srgb"
	"github.com/janearc/puzzlemouth/pzm"
	"golang.org/x/term"
)

// resolveVerb prepares a candidate without writing to the checkout or index.
func resolveVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	args := call.Args()
	if len(args) != 1 {
		return fmt.Errorf("resolve needs one conflicted path")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) ||
		!term.IsTerminal(int(os.Stdout.Fd())) {
		return fmt.Errorf("resolve needs an interactive terminal; " +
			"no candidate was written")
	}
	path := args[0]
	if !filepath.IsLocal(path) {
		return fmt.Errorf("resolve needs a path inside the repository")
	}
	path = filepath.ToSlash(filepath.Clean(path))
	options := &git.PlainOpenOptions{
		DetectDotGit: true, EnableDotGitCommonDir: true,
	}
	opened, err := git.PlainOpenWithOptions(here.Dir(), options)
	if err != nil {
		return err
	}
	index, err := opened.Storer.Index()
	if err != nil {
		return err
	}
	stages := map[int]filemode.FileMode{}
	for _, entry := range index.Entries {
		if entry.Name == path {
			stages[int(entry.Stage)] = entry.Mode
		}
	}
	if len(stages) != 3 || stages[1] == 0 || stages[2] == 0 ||
		stages[3] == 0 || stages[1] != stages[2] ||
		stages[2] != stages[3] ||
		(stages[2] != filemode.Regular &&
			stages[2] != filemode.Executable) {
		return fmt.Errorf("%s: unsupported conflict stages or "+
			"file modes; leave it unresolved and "+
			"resolve separately", path)
	}
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(path))
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return fmt.Errorf("%s is not a regular file", path)
	}
	const maxConflictBytes = 10 << 20
	body, err := io.ReadAll(io.LimitReader(file, maxConflictBytes+1))
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if len(body) > maxConflictBytes {
		return fmt.Errorf("%s is too large to resolve here", path)
	}
	hunks, err := conflicts(body)
	if err != nil {
		return err
	}
	if len(hunks) == 0 {
		return fmt.Errorf("%s has no recognized conflict hunks; "+
			"nothing was written", path)
	}
	saved, err := resolveScreen(path, body)
	if err != nil {
		return err
	}
	if saved != "" {
		fmt.Fprintf(call.Out(), "candidate: %s\n"+
			"The checkout and index remain untouched. "+
			"The candidate reflects an earlier snapshot; "+
			"check the current file and remaining "+
			"conflict markers "+
			"before applying it and staging the result.\n", saved)
	}
	return nil
}

//go:embed resolve.css
var resolveColours string

// resolverStyles reads the shipped colourway or the operator's CSS once.
func resolverStyles() (uv.Style, uv.Style, error) {
	source := resolveColours
	if path := os.Getenv("GAME_THEME"); path != "" {
		contents, err := os.ReadFile(path)
		if err != nil {
			return uv.Style{}, uv.Style{},
				fmt.Errorf("theme: %w", err)
		}
		source = string(contents)
	}
	sheet := css.Read(source)
	for _, required := range []string{"ground", "ink"} {
		if _, ok := sheet.Roles.Get(required); !ok {
			return uv.Style{}, uv.Style{},
				fmt.Errorf("theme lacks %s", required)
		}
	}
	roles := colourway.Resolve(sheet.Roles)
	ground, _ := roles.Of("ground")
	bg, ok := srgb.FromSwatch(ground)
	if !ok {
		return uv.Style{}, uv.Style{}, fmt.Errorf(
			"theme ground cannot be converted to sRGB")
	}
	style := func(role string) (uv.Style, error) {
		shade, _ := roles.Of(role)
		fg, ok := srgb.FromSwatch(shade)
		if !ok {
			return uv.Style{}, fmt.Errorf(
				"theme %s cannot be converted to sRGB", role)
		}
		return uv.Style{Fg: fg, Bg: bg}, nil
	}
	ink, err := style("ink")
	if err != nil {
		return uv.Style{}, uv.Style{}, err
	}
	heading, err := style("heading")
	return ink, heading, err
}

// surrounding returns a few lines of context on each side of the hunk.
func surrounding(body []byte, h conflict) (string, string) {
	prefix := strings.TrimSuffix(string(body[:h.start]), "\n")
	before := strings.Split(prefix, "\n")
	after := strings.Split(string(body[h.end:]), "\n")
	if len(before) > 3 {
		before = before[len(before)-3:]
	}
	if len(after) > 3 {
		after = after[:3]
	}
	return strings.Join(before, "\n"), strings.Join(after, "\n")
}

// resolveScreen lets the operator prepare a private candidate.
func resolveScreen(path string, body []byte) (saved string, failure error) {
	ink, heading, err := resolverStyles()
	if err != nil {
		return "", err
	}
	t := uv.DefaultTerminal()
	scr := t.Screen()
	if err := t.Start(); err != nil {
		_ = t.Stop()
		return "", err
	}
	defer t.Stop()
	scr.EnterAltScreen()
	w, h, err := t.GetSize()
	if err != nil {
		return "", err
	}
	scr.Resize(w, h)
	selected, scroll, column := 0, 0, 0
	message := ""
	original := bytes.Clone(body)
	defer func() {
		if failure == nil || bytes.Equal(body, original) {
			return
		}
		candidate, err := saveCandidate(body)
		if err != nil {
			failure = fmt.Errorf("%w; could not save "+
				"in-memory candidate: %v", failure, err)
			return
		}
		failure = fmt.Errorf("%w; in-memory candidate kept at %s",
			failure, candidate)
	}()
	discard := false
	hunks, parseErr := conflicts(body)
	var lines []string
	refresh := func() {
		var content string
		if parseErr != nil {
			content = "Unparseable conflict markers: " +
				parseErr.Error() + "\nEdit to repair; " +
				"saving preserves this as an " +
				"incomplete candidate."
		} else if len(hunks) > 0 {
			c := hunks[selected]
			before, after := surrounding(body, c)
			content = "CONTEXT BEFORE:\n" + before +
				"\nHEAD (current branch):\n" + string(c.ours)
			if c.base != nil {
				content += "\nBASE:\n" + string(c.base)
			}
			content += "\nINCOMING:\n" + string(c.theirs) +
				"\nCONTEXT AFTER:\n" + after
		} else {
			content = "No standard conflict markers remain. " +
				"Save, then inspect the candidate " +
				"for remaining " +
				"conflicts before applying it."
		}
		lines = strings.Split(content, "\n")
	}
	refresh()

	draw := func() error {
		screen.Clear(scr)
		ctx := screen.NewContext(scr)
		ctx.SetStyle(heading)
		ctx.DrawString("Candidate only: checkout and index "+
			"stay untouched", 0, 0)
		ctx.SetStyle(ink)
		status := fmt.Sprintf("%s  conflict %d/%d", safeLine(path),
			min(selected+1, len(hunks)), len(hunks))
		ctx.DrawString(status, 0, 1)
		ctx.DrawString(safeLine(message), 0, 2)
		ctx.DrawString("> HEAD  < incoming  n/p conflict  "+
			"arrows scroll  "+
			"e edit  s save  q quit", 0, 3)
		for y := 4; y < h && y-4+scroll < len(lines); y++ {
			line := []rune(safeLine(lines[y-4+scroll]))
			if column < len(line) {
				ctx.DrawString(string(line[column:]), 0, y)
			}
		}
		scr.Render()
		return scr.Flush()
	}
	if err := draw(); err != nil {
		return "", err
	}
	for event := range t.Events() {
		switch e := event.(type) {
		case uv.WindowSizeEvent:
			w, h = e.Width, e.Height
			scr.Resize(w, h)
		case uv.KeyPressEvent:
			key := uv.Key(e)
			if e.MatchString("q", "ctrl+c") {
				if !bytes.Equal(body, original) && !discard {
					message = "Unsaved changes: " +
						"press q again to discard, " +
						"or s to save"
					discard = true
					break
				}
				return "", nil
			}
			discard = false
			if parseErr != nil {
				message = parseErr.Error()
			}
			plain := key.Mod&(uv.ModCtrl|uv.ModAlt|uv.ModMeta|
				uv.ModHyper|uv.ModSuper) == 0
			switch {
			case plain && len(hunks) > 0 && parseErr == nil &&
				(e.MatchString(">") || e.MatchString("<")):
				body = takeConflict(body, hunks[selected],
					e.MatchString("<"))
				hunks, parseErr = conflicts(body)
				if selected >= len(hunks) && selected > 0 {
					selected--
				}
				scroll = 0
				message = "choice kept in memory"
				refresh()
			case e.MatchString("n") && len(hunks) > 0:
				selected = (selected + 1) % len(hunks)
				scroll = 0
				refresh()
			case e.MatchString("p") && len(hunks) > 0:
				selected = (selected + len(hunks) - 1) %
					len(hunks)
				scroll = 0
				refresh()
			case e.MatchString("up") && scroll > 0:
				scroll--
			case e.MatchString("down"):
				if scroll+1 < len(lines) {
					scroll++
				}
			case e.MatchString("left") && column > 0:
				column--
			case e.MatchString("right"):
				column++
			case e.MatchString("e"):
				edited, editErr := editCandidate(t, body)
				if editErr != nil {
					var recovery editRecoveryError
					if errors.As(editErr, &recovery) {
						return "", editErr
					}
					message = editErr.Error()
					break
				} else {
					body = edited
					selected, scroll = 0, 0
					message = "edited in memory"
					hunks, parseErr = conflicts(body)
					refresh()
				}
				scr.EnterAltScreen()
				w, h, err = t.GetSize()
				if err != nil {
					return "", err
				}
				scr.Resize(w, h)
			case e.MatchString("s"):
				name, saveErr := saveCandidate(body)
				if saveErr != nil {
					message = saveErr.Error()
					break
				}
				return name, nil
			}
		}
		if err := draw(); err != nil {
			return "", err
		}
	}
	return "", nil
}

// saveCandidate writes a private file, never a path in the checkout.
func saveCandidate(body []byte) (string, error) {
	file, err := os.CreateTemp("", "game-conflict-candidate-*")
	if err != nil {
		return "", err
	}
	_, err = file.Write(body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}
