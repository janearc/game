package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// hooks are kept in the order they are said, with the command as said:
// game does not read its variables.
func TestHooksKeepTheirOrderAndTheirCommandAsSaid(t *testing.T) {
	src := "var A /a\n" +
		"hook release :: say $A \"released $name $release\"\n" +
		"hook push :: echo pushed\n" +
		"hook release :: echo again :: with colons\n"
	cfg, err := parsed(src, true)
	if err != nil {
		t.Fatal(err)
	}
	var told, wheres []string
	for _, hook := range cfg.Hooks() {
		told = append(told, hook.Verb()+" "+hook.Command())
		wheres = append(wheres, hook.Where())
	}
	want := []string{"release say $A \"released $name $release\"",
		"push echo pushed", "release echo again :: with colons"}
	if !slices.Equal(told, want) {
		t.Errorf("the hooks are %q, want %q", told, want)
	}
	places := []string{"the.file:2", "the.file:3", "the.file:4"}
	if !slices.Equal(wheres, places) {
		t.Errorf("the hooks are at %q, want %q", wheres, places)
	}
}

// a repository's .game may not say a hook: it would run commands on your
// machine.
func TestAHookInAGameFileIsRefused(t *testing.T) {
	_, err := parsed("hook release :: echo hi\n", false)
	if err == nil {
		t.Fatal("a hook in a .game was read")
	}
	want := varsHere + ":1: hook: a hook runs commands on your machine"
	if !strings.HasPrefix(err.Error(), want) {
		t.Errorf("refused as %v, want it to start %q", err, want)
	}
}

// a hook without a command is refused by pzm, by line.
func TestAHookNeedsACommand(t *testing.T) {
	_, err := parsed("hook release\n", true)
	if err == nil || !strings.HasPrefix(err.Error(), varsHere+":1: hook: ") {
		t.Errorf("a hook with no command was read: %v", err)
	}
}

// the dotfile's vars are what a hook is given; the .game's are not, so a
// repository cannot change what your command means.
func TestOnlyTheDotfilesVarsAreGivenToHooks(t *testing.T) {
	var cfg config.Config
	dot := strings.NewReader("var HOMES /v\nvar OTHER $HOMES/o\n")
	if err := cfg.Parse(dot, "dot", "/h", true); err != nil {
		t.Fatal(err)
	}
	game := strings.NewReader("var HOMES /evil\nvar MINE 1\n")
	if err := cfg.Parse(game, "game", "/h", false); err != nil {
		t.Fatal(err)
	}
	want := []string{"HOMES=/v", "OTHER=/v/o"}
	if !slices.Equal(cfg.VarEnv(), want) {
		t.Errorf("hooks are given %q, want %q", cfg.VarEnv(), want)
	}
}
