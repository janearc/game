package mutants

import (
	"errors"
	"strings"
	"testing"
)

// the workers' copies that share one digest give it, with no error.
func TestWorkersCopiesThatAgreeGiveTheirDigest(t *testing.T) {
	t.Parallel()
	got, err := agreed([]string{"ab", "ab", "ab"}, make([]error, 3))
	if err != nil || got != "ab" {
		t.Errorf("agreed on %q, %v", got, err)
	}
}

// the anti-tests: a copy that differs from worker 0's, one whose digest
// could not be made, and one that is empty are each an error that names
// the worker, so a caller treats the key as moved.
func TestWorkersCopiesThatDifferOrFailAreAnError(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		digests []string
		errs    []error
		want    string
	}{
		"differs": {[]string{"ab", "ab", "cd"}, make([]error, 3),
			"worker 2's copy of what lies beside the tree is not worker 0's"},
		"failed": {[]string{"ab", ""}, []error{nil, errors.New("gone")},
			"worker 1's copy: gone"},
		"empty": {[]string{"ab", ""}, make([]error, 2),
			"worker 1's copy is empty"},
	}
	for name, each := range cases {
		got, err := agreed(each.digests, each.errs)
		if err == nil || got != "" || !strings.Contains(err.Error(),
			each.want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
