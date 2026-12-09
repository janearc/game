package sticky

import (
	"fmt"
	"strings"

	"github.com/janearc/game/internal/repo"
)

const claimRef = "refs/game/pairing"

// Push publishes the branch and any change of pairing ownership as one
// road transaction. A retry infers the same ownership from the committed
// tree even after the process performing stick or unstick has exited.
func Push(here repo.Repo, road, branch string) (string, error) {
	ref := "refs/heads/" + branch
	tip, err := here.Git("rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	entry, err := here.Git("ls-tree", tip, "--", stickyFile)
	if err != nil {
		return "", err
	}
	listed, err := here.Git("ls-remote", "--refs", "--", road, claimRef)
	if err != nil {
		return "", err
	}
	current, _, _ := strings.Cut(listed, "\t")
	// Pin the branch update to the tree inspected above.
	branchSpec := tip + ":" + ref
	plain := func() (string, error) {
		return here.Git("push", "--porcelain", "--", road, branchSpec)
	}
	if entry == "" && current == "" {
		return plain()
	}

	// A new claim on the same branch has a distinct token. A stale release
	// may never delete it, even after the earlier owner has gone.
	added, err := here.Git("log", "--first-parent", "--diff-filter=A", "-1",
		"--format=%H", tip, "--", stickyFile)
	if err != nil {
		return "", err
	}
	if added == "" && entry == "" {
		return plain()
	}
	if added == "" {
		return "", fmt.Errorf("cannot identify the pairing claim on %s", branch)
	}
	token, err := here.GitIn(branch+"\n"+added+"\n",
		"hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	update := token + ":" + claimRef
	if entry == "" {
		if current != token {
			return plain()
		}
		update = ":" + claimRef
	} else if current != "" && current != token {
		return "", fmt.Errorf("another pairing claim holds the road; "+
			"unstick it before publishing %s", branch)
	} else if current == "" {
		// A road first used by older versions can have the file and no
		// coordination ref yet. Adopt its branch or refuse a competing one.
		existing, err := holder(here, road)
		if err != nil {
			return "", err
		}
		if existing != nil && existing.branch != branch {
			return "", fmt.Errorf("%s already holds the road on %s",
				existing.holder, existing.branch)
		}
	}
	return here.Git("push", "--porcelain", "--atomic",
		"--force-with-lease="+claimRef+":"+current, "--", road, branchSpec, update)
}
