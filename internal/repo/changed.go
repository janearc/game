package repo

import (
	"fmt"
	"strings"
)

// Changed lists the files added or modified between rev and to, as git
// names them from the root of the tree. a deleted file is not listed,
// and a rename is read as a delete and an add, so the new name is
// listed.
//
// the listing is read with -z, so a path comes as committed.
//
// a rev that begins with a hyphen, or that git cannot resolve to a
// commit, is refused by name.
func (here Repo) Changed(rev, to string) ([]string, error) {
	if strings.HasPrefix(rev, "-") {
		return nil, fmt.Errorf("%q begins with a hyphen, so git would "+
			"read it as an option, not a revision", rev)
	}
	if _, err := here.Git("rev-parse", "--verify", "--quiet",
		rev+"^{commit}"); err != nil {
		return nil, fmt.Errorf("%q is not a revision git can find in "+
			"this repository", rev)
	}
	listed, err := here.Raw("diff", "--name-only", "-z", "--no-renames",
		"--diff-filter=AM", rev, to, "--")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, file := range strings.Split(listed, "\x00") {
		if file != "" {
			out = append(out, file)
		}
	}
	return out, nil
}
