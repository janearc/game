package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// convertIn runs game convert with these flags in a directory holding
// the files, and says what it said, what it said on standard error, and
// the exit.
func convertIn(t *testing.T, dir string, args ...string) (string, string,
	int) {
	t.Helper()
	var out, errs bytes.Buffer
	home := t.TempDir()
	code := runPzm(append([]string{"convert"}, args...), dir, home, home,
		strings.NewReader(""), &out, &errs)
	return out.String(), errs.String(), code
}

// repoWith is a directory holding a .game of this text.
func repoWith(t *testing.T, game string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".game"), []byte(game),
		fileMode); err != nil {
		t.Fatal(err)
	}
	return dir
}

// convert writes .game5, says each file and the game line it dropped,
// leaves .game, and says the two give the same configuration.
func TestConvertVerbWritesAndSaysSo(t *testing.T) {
	dir := repoWith(t, "game 0.4.0\nname x\nomit drafts\n")
	said, errs, code := convertIn(t, dir)
	body, err := os.ReadFile(filepath.Join(dir, ".game5", "omissions",
		"paths.game"))
	game, _ := os.ReadFile(filepath.Join(dir, ".game"))
	if code != exitOK || err != nil || string(body) != "drafts\n" ||
		!strings.Contains(said, "wrote .game5/omissions/paths.game") ||
		!strings.Contains(said, "game line, game 0.4.0, is not written") ||
		!strings.Contains(said, "give the same configuration") ||
		!strings.Contains(string(game), "omit drafts") {
		t.Errorf("exit %d, said %q, errs %q, err %v", code, said, errs,
			err)
	}
}

// the anti-test: a --dry-run says "would write" and writes nothing.
func TestConvertVerbDryRunWritesNothing(t *testing.T) {
	dir := repoWith(t, "name x\nomit drafts\n")
	said, errs, code := convertIn(t, dir, "--dry-run")
	_, err := os.Stat(filepath.Join(dir, ".game5"))
	if code != exitOK || !os.IsNotExist(err) ||
		!strings.Contains(said, "would write .game5/omissions/paths.game") ||
		strings.Contains(said, "would run game") ||
		strings.Contains(said, "wrote ") {
		t.Errorf("exit %d, said %q, errs %q, err %v", code, said, errs,
			err)
	}
}

// a second convert writes nothing, says so and what to do, and fails.
func TestConvertVerbTwiceWritesNothing(t *testing.T) {
	dir := repoWith(t, "name x\nomit drafts\n")
	convertIn(t, dir)
	mark := filepath.Join(dir, ".game5", "omissions", "paths.game")
	if err := os.WriteFile(mark, []byte("mine\n"), fileMode); err != nil {
		t.Fatal(err)
	}
	_, errs, code := convertIn(t, dir)
	body, _ := os.ReadFile(mark)
	if code == exitOK || string(body) != "mine\n" ||
		!strings.Contains(errs, "already here") ||
		!strings.Contains(errs, "remove it") {
		t.Errorf("exit %d, errs %q, body %q", code, errs, body)
	}
}

// the anti-test: before any .game5, convert writes.
func TestAntiConvertVerbTwiceWritesNothing(t *testing.T) {
	dir := repoWith(t, "name x\n")
	if _, _, code := convertIn(t, dir); code != exitOK {
		t.Errorf("exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, ".game5")); err != nil {
		t.Error(err)
	}
}

// a conversion that does not read back as the same is told, fails, and
// leaves what it wrote: a $name does not reach a file of its own.
func TestConvertVerbSaysWhatDiffers(t *testing.T) {
	dir := repoWith(t, "name x\nomit $name/out\n")
	said, errs, code := convertIn(t, dir)
	_, err := os.Stat(filepath.Join(dir, ".game5", "project.game"))
	if code == exitOK || err != nil ||
		!strings.Contains(said, "differs: ") ||
		!strings.Contains(errs, "do not give the same") {
		t.Errorf("exit %d, said %q, errs %q", code, said, errs)
	}
}

// the anti-test: with a var it reads back the same.
func TestAntiConvertVerbSaysWhatDiffers(t *testing.T) {
	dir := repoWith(t, "var V x\nomit $V/out\n")
	said, errs, code := convertIn(t, dir)
	if code != exitOK || strings.Contains(said, "differs") {
		t.Errorf("exit %d, said %q, errs %q", code, said, errs)
	}
}

// convert takes no words, and a repository with no .game is refused.
func TestConvertVerbRefuses(t *testing.T) {
	dir := repoWith(t, "name x\n")
	_, errs, code := convertIn(t, dir, "now")
	if code == exitOK || !strings.Contains(errs, "takes no words") {
		t.Errorf("exit %d, errs %q", code, errs)
	}
	_, errs, code = convertIn(t, t.TempDir())
	if code == exitOK || !strings.Contains(errs, "convert:") {
		t.Errorf("exit %d, errs %q", code, errs)
	}
}

// the anti-test: no words and a .game is converted.
func TestAntiConvertVerbRefuses(t *testing.T) {
	if _, _, code := convertIn(t, repoWith(t, "name x\n")); code != exitOK {
		t.Errorf("exit %d", code)
	}
}

// a dry run in a repository with no .game is refused, and writes nothing.
func TestConvertVerbDryRunWithNoGame(t *testing.T) {
	dir := t.TempDir()
	_, errs, code := convertIn(t, dir, "--dry-run")
	_, err := os.Stat(filepath.Join(dir, ".game5"))
	if code == exitOK || !os.IsNotExist(err) ||
		!strings.Contains(errs, "convert:") {
		t.Errorf("exit %d, errs %q, err %v", code, errs, err)
	}
}

// a repository that cannot be written to is told, and is not said to
// have a .game5 already.
func TestConvertVerbSaysAWriteThatFails(t *testing.T) {
	dir := repoWith(t, "name x\n")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	_, errs, code := convertIn(t, dir)
	if code == exitOK || strings.Contains(errs, "already here") {
		t.Errorf("exit %d, errs %q", code, errs)
	}
}
