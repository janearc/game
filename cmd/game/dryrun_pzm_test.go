package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// through the command, --dry-run on release push shows a plan and not the
// bare "would run" line; this game, built by go, is refused at the stamp.
func TestDryRunOfReleasePushIsAPlan(t *testing.T) {
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	lines := append([]string{"author ada"}, block("x", "", dist)...)
	home := writeDotfile(t, lines)
	if err := os.WriteFile(one.Path(".game"), []byte("name x\n"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := runPzm([]string{"release", "push", "v1", "--dry-run"},
		one.Dir(), home, home, strings.NewReader(""), &out, &errs)
	if strings.Contains(out.String(), "would run game release") {
		t.Errorf("the dry run only said it would run:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "dry run: the push would refuse at "+
		"stamp") || code == exitOK {
		t.Errorf("exit %d, said:\n%s", code, out.String())
	}
}

// dryRelease runs game with these words in a clone whose release v1 is
// prepared for a dist on this machine, and says what came out, what was
// said on standard error, the exit, and the refs dist holds after.
func dryRelease(t *testing.T, args ...string) (said, errs string, code int,
	refs string) {
	t.Helper()
	one, _, _, dist := stickyFixture(t)
	preparedAt(t, one, dist)
	home := writeDotfile(t, dotLines(dist))
	if err := os.WriteFile(one.Path(".game"), []byte("name x\n"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	var out, bad bytes.Buffer
	code = runPzm(args, one.Dir(), home, home, strings.NewReader(""), &out,
		&bad)
	return out.String(), bad.String(), code, refsOn(t, dist)
}

// release push with no tag, under --dry-run, gives the form's refusal and
// a nonzero exit, as the push does, and is not "would run".
func TestDryRunOfReleasePushWithNoTagIsTheFormsRefusal(t *testing.T) {
	said, errs, code, refs := dryRelease(t, "release", "push", "--dry-run")
	if code == exitOK || strings.Contains(said, "would run") ||
		!strings.Contains(errs, "release wants a tag: game release "+
			"push TAG") || refs != "" {
		t.Errorf("exit %d, said %q, errs %q, dist %q", code, said, errs,
			refs)
	}
}

// a word release does not know is the form's refusal under --dry-run.
func TestDryRunOfReleasePushWithAStrayWordIsTheFormsRefusal(t *testing.T) {
	said, errs, code, _ := dryRelease(t, "release", "push", "v1", "v2",
		"--dry-run")
	if code == exitOK || strings.Contains(said, "would run") ||
		!strings.Contains(errs, `"v2" is not a word release knows`) {
		t.Errorf("exit %d, said %q, errs %q", code, said, errs)
	}
}

// a flag the form does not take is refused under --dry-run as it is
// without: here --pr on a release that is not a push.
func TestDryRunOfAFlagTheFormDoesNotTakeIsRefused(t *testing.T) {
	said, errs, code, _ := dryRelease(t, "release", "v1", "--pr",
		"--dry-run")
	if code == exitOK || strings.Contains(said, "would run") ||
		!strings.Contains(errs, "release: --pr is a flag it does not "+
			"take") {
		t.Errorf("exit %d, said %q, errs %q", code, said, errs)
	}
}

// a flag a push does not take is a refusal the plan says and goes on
// past, and the plan is still a plan.
func TestDryRunOfPushWithAFlagItDoesNotTakeIsAPlanThatRefuses(t *testing.T) {
	said, _, code, _ := dryRelease(t, "release", "push", "v1",
		"--i-mean-it", "--dry-run")
	if code == exitOK || !strings.Contains(said, "check: refuses at "+
		"flags: release push: --i-mean-it is a flag it does not take") {
		t.Errorf("exit %d, said %q", code, said)
	}
}

// the flag may come before the verb's words: the dry run is a plan, and
// nothing reaches dist.
func TestDryRunBeforeThePushWordsIsAPlan(t *testing.T) {
	said, errs, code, refs := dryRelease(t, "release", "--dry-run", "push",
		"v1")
	wasPlan(t, said, errs, code, refs, "stamp")
}

// the tag may come before the form, with a flag between the form and
// --dry-run: still a plan, and nothing reaches dist.
func TestDryRunAfterTagFormAndFlagIsAPlan(t *testing.T) {
	said, errs, code, refs := dryRelease(t, "release", "v1", "push", "--pr",
		"--dry-run")
	wasPlan(t, said, errs, code, refs, "github repository")
	if !strings.Contains(said, "check: refuses at github repository: "+
		"--pr opens a pull request on GitHub") {
		t.Errorf("--pr was not planned: %q", said)
	}
}

// the flag first of all, before the verb: pzm takes it as the dry run of
// release push, and nothing reaches dist.
func TestDryRunFirstOfAllIsAPlan(t *testing.T) {
	said, errs, code, refs := dryRelease(t, "--dry-run", "release", "push",
		"v1")
	wasPlan(t, said, errs, code, refs, "stamp")
}

// wasPlan fails the test unless what came out is a plan that refuses at
// the step given (a game built by go refuses at the stamp), with a
// nonzero exit, that never says "would run", and that left dist with no
// refs.
func wasPlan(t *testing.T, said, errs string, code int, refs,
	step string) {
	t.Helper()
	if !strings.Contains(said, "dry run: the push would refuse at "+
		step+"\n") ||
		strings.Contains(said, "would run game") || code == exitOK ||
		refs != "" {
		t.Errorf("exit %d, said %q, errs %q, dist %q", code, said, errs,
			refs)
	}
}

// any other verb's --dry-run still only says what it would run.
func TestDryRunOfOtherVerbsStillSaysWhatItWouldRun(t *testing.T) {
	var out bytes.Buffer
	code := runPzm([]string{"push", "--dry-run"}, t.TempDir(), t.TempDir(),
		t.TempDir(), strings.NewReader(""), &out, &bytes.Buffer{})
	if code != exitOK || out.String() != "would run game push\n" {
		t.Errorf("exit %d, said %q", code, out.String())
	}
}
