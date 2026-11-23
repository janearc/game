package main

import (
	"fmt"
	"strings"
)

// explainRejectedPush adds a next step only when Git's porcelain report
// says this branch was rejected as a non-fast-forward or needs fetching.
// A denied credential or a remote hook keeps its original error.
func explainRejectedPush(err error, said, branch string) error {
	if !nonFastForwardPush(said, branch) {
		return err
	}
	return fmt.Errorf("%w\n\nThe push output reports a non-fast-forward "+
		"or missing road history. Run game pull preview, then use the "+
		"printed game pull merge --expect <road-commit> "+
		"--expect-head <local-commit>. Choose the same road if prompted; "+
		"add --sign to sign the merge.", err)
}

// nonFastForwardPush reads only Git's tab-separated result for the branch
// Game pushed. Unknown reason text is left to Git rather than guessed at.
func nonFastForwardPush(said, branch string) bool {
	for _, line := range strings.Split(said, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[0] != "!" ||
			(fields[2] != "[rejected] (non-fast-forward)" &&
				fields[2] != "[rejected] (fetch first)") {
			continue
		}
		_, destination, found := strings.Cut(fields[1], ":")
		if found && destination == "refs/heads/"+branch {
			return true
		}
	}
	return false
}
