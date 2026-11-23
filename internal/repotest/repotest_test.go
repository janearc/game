package repotest_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repotest"
)

// asked is what a git started now says maintenance.auto is.
func asked(t *testing.T) string {
	t.Helper()
	out, _ := exec.Command("git", "config", "maintenance.auto").Output()
	return strings.TrimSpace(string(out))
}

// a git started after QuietGit reads maintenance as off.
func TestAGitStartedAfterQuietGitHasNoMaintenance(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "")
	if err := repotest.QuietGit(); err != nil {
		t.Fatal(err)
	}
	if got := asked(t); got != "false" {
		t.Errorf("maintenance.auto is %q after QuietGit", got)
	}
}

// the anti-test: with no setting given, git does not read it as off, so
// the test above can fail.
func TestAntiAGitWithNoSettingHasMaintenance(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "")
	t.Setenv("GIT_CONFIG_KEY_0", "")
	t.Setenv("GIT_CONFIG_VALUE_0", "")
	if got := asked(t); got == "false" {
		t.Errorf("maintenance.auto is off with nothing set")
	}
}

// settings the process already gives git stay, and the new one comes
// after them.
func TestQuietGitKeepsTheSettingsBefore(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "before")
	if err := repotest.QuietGit(); err != nil {
		t.Fatal(err)
	}
	name, _ := exec.Command("git", "config", "user.name").Output()
	if got := strings.TrimSpace(string(name)); got != "before" {
		t.Errorf("user.name is %q after QuietGit", got)
	}
	if got := asked(t); got != "false" {
		t.Errorf("maintenance.auto is %q after QuietGit", got)
	}
}

// a count of nothing is a count: the setting is the first.
func TestQuietGitTakesACountOfNothing(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "0")
	if err := repotest.QuietGit(); err != nil {
		t.Fatal(err)
	}
	if got := asked(t); got != "false" {
		t.Errorf("maintenance.auto is %q after a count of 0", got)
	}
}

// a count that is not one is refused.
func TestQuietGitRefusesACountThatIsNotOne(t *testing.T) {
	for _, text := range []string{"two", "-1"} {
		t.Setenv("GIT_CONFIG_COUNT", text)
		if err := repotest.QuietGit(); err == nil ||
			!strings.Contains(err.Error(), "not a count") {
			t.Errorf("a count of %q: %v", text, err)
		}
	}
}
