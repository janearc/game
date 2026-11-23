// Package repotest is for tests that make repositories with the real git.
//
// git commit starts `git maintenance run --auto --detach`, which can still
// be writing in .git/objects after the commit returns. A test that removes
// its folder then can fail with the folder not empty.
//
// Only tests import it.
package repotest

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/janearc/game/internal/count"
)

// the variables git reads settings from, defined by the environment
// section of git help config: a count, and a key and a value for each.
const (
	countName = "GIT_CONFIG_COUNT"
	keyLead   = "GIT_CONFIG_KEY_"
	valueLead = "GIT_CONFIG_VALUE_"
)

// the settings that keep a test's git on this machine, whatever remote a
// mistake names: only the file protocol, an ssh that fails at once, and
// no agent for ssh to ask for a key.
const (
	allowedName  = "GIT_ALLOW_PROTOCOL"
	sshName      = "GIT_SSH_COMMAND"
	agentName    = "SSH_AUTH_SOCK"
	onlyFile     = "file"
	failingShell = "false"
)

// QuietGit turns git's own maintenance off for every git this process and
// the processes it starts run, after any settings it already gives git
// that way. it also keeps those gits on this machine: none can reach a
// remote or ask an ssh agent for a key.
func QuietGit() error {
	given := count.Nothing
	if text := os.Getenv(countName); text != "" {
		parsed, err := strconv.Atoi(text)
		if err != nil || parsed < count.Nothing {
			return fmt.Errorf("%s is %q, not a count", countName,
				text)
		}
		given = parsed
	}
	at := strconv.Itoa(given)
	settings := strconv.Itoa(count.Next(given))
	return errors.Join(
		os.Setenv(keyLead+at, "maintenance.auto"),
		os.Setenv(valueLead+at, "false"),
		os.Setenv(countName, settings),
		os.Setenv(allowedName, onlyFile),
		os.Setenv(sshName, failingShell),
		os.Unsetenv(agentName),
	)
}
