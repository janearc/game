package evidence

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/count"
)

// mutationEnding is the end of a mutation result's file name, beside a
// record's under the same sum.
const mutationEnding = ".mutation" + ending

// stops is why a filed mutation run stopped: every mutant ran, the
// interval was narrow enough, or the budget was spent.
var stops = []string{"every", "interval", "spent"}

// Mutation is one package's mutation result under a key: the score and
// its interval in percent, what ran, why it stopped, and when. A census
// has Low and High equal to Score.
type Mutation struct {
	// Package and Sum are the key it is filed under.
	Package, Sum string
	// Score, Low and High are in percent.
	Score, Low, High float64
	// Run and Total are the mutants run and the package's mutants.
	Run, Total int
	// Survivors is those that survived and no reason lets by.
	Survivors int
	// Stopped is every, interval or spent.
	Stopped string
	// Sampled is whether it was a sample, and Seed its draw's seed.
	Sampled bool
	Seed    uint64
	// When is when the run ended, as the caller says.
	When time.Time
}

// mutationName is where a mutation result is filed.
func mutationName(pkg, sum string) (string, error) {
	where, err := name(pkg, sum)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(where, ending) + mutationEnding, nil
}

// PutMutation files a mutation result under its key. One filed that ran
// as many mutants or more is left as it is, and that is not an error;
// one that ran fewer, or cannot be read, is replaced.
func (store *Store) PutMutation(made Mutation) error {
	where, err := mutationName(made.Package, made.Sum)
	if err != nil {
		return err
	}
	if !slices.Contains(stops, made.Stopped) {
		return fmt.Errorf("evidence: %q is not why a run stops",
			made.Stopped)
	}
	was, filed, err := store.GetMutation(made.Package, made.Sum)
	if err != nil && !IsWarning(err) {
		return err
	}
	if filed && was.Run >= made.Run {
		return nil
	}
	raw, err := json.MarshalIndent(made, "", "\t")
	if err != nil {
		return err
	}
	if err := store.Ignore("results"); err != nil {
		return err
	}
	return store.write(where, append(raw, '\n'))
}

// GetMutation is the mutation result filed under a package and sum. ok
// is false when there is none; a file there that is not one is none,
// and the error is a Warning about it.
func (store *Store) GetMutation(pkg, sum string) (Mutation, bool, error) {
	where, err := mutationName(pkg, sum)
	if err != nil {
		return Mutation{}, false, err
	}
	made, err := store.readMutation(where)
	if err == nil && (made.Package != pkg || made.Sum != sum) {
		err = Warning{where, "the result is for another key; not used"}
	}
	if err != nil {
		return Mutation{}, false, absent(err)
	}
	return made, true, nil
}

// readMutation is the mutation result in a file, or the Warning that it
// is not one.
func (store *Store) readMutation(where string) (Mutation, error) {
	raw, err := store.plain(where)
	if err != nil {
		return Mutation{}, err
	}
	var made Mutation
	if err := json.Unmarshal(raw, &made); err != nil {
		return Mutation{}, Warning{where, "not a mutation result (" +
			err.Error() + "); not used"}
	}
	if !slices.Contains(stops, made.Stopped) {
		return Mutation{}, Warning{where, fmt.Sprintf(
			"stopped %q is not why a run stops; not used",
			made.Stopped)}
	}
	return made, nil
}

// LatestMutation is the package's mutation result with the newest When;
// of equal times, the one of the larger sum. Files that are not results
// are skipped and the error is a Warning for each, with ok still true if
// any result was good. Look at ok first.
func (store *Store) LatestMutation(pkg string) (Mutation, bool, error) {
	dir, err := folder(pkg)
	if err != nil {
		return Mutation{}, false, err
	}
	entries, err := store.entries(dir)
	if err != nil {
		return Mutation{}, false, err
	}
	var best Mutation
	var found bool
	var warned []error
	for _, entry := range entries {
		sum, isResult := strings.CutSuffix(entry, mutationEnding)
		if !isResult || !isSum(sum) {
			continue
		}
		made, ok, err := store.GetMutation(pkg, sum)
		if err != nil {
			warned = append(warned, err)
		}
		if ok && (!found || newerMutation(made, best)) {
			best, found = made, true
		}
	}
	return best, found, errors.Join(warned...)
}

// newerMutation is whether one result is later than another, by When
// and then by sum.
func newerMutation(one, other Mutation) bool {
	return cmp.Or(
		one.When.Compare(other.When),
		strings.Compare(one.Sum, other.Sum),
	) > count.Nothing
}

// plain is the bytes of a plain file of the repository; a file that is
// not plain is a Warning, and one that is not there is fs.ErrNotExist.
func (store *Store) plain(where string) ([]byte, error) {
	info, err := store.root.Lstat(where)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, Warning{where, "not a plain file; not used"}
	}
	return store.root.ReadFile(where)
}

// isMutation is whether a name in a package's folder is a mutation
// result's, which Latest passes over.
func isMutation(entry string) bool {
	return strings.HasSuffix(entry, mutationEnding)
}
