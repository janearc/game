package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

// outcomeFolderEnding is the end of the folder beside a package's
// records that holds the outcomes of its mutants, under the same sum.
const outcomeFolderEnding = ".mutants"

// Outcome is what became of one mutant, under the test key of its
// package and the mutant's own sum.
type Outcome struct {
	// Package and Sum are the package's test key.
	Package, Sum string
	// Mutant is the mutant's sum.
	Mutant string
	// Identity is the mutant as it is known across runs: its name, and
	// which of the mutants of that name in its function it is, so that
	// two changes of the same text in one function are two.
	Identity string
	// Name is how the mutant is known in a report, and File and Line
	// where it is.
	Name, File string
	Line       int
	// State is killed, survived, unbuildable, timed out or broken.
	State string
	// Failing is the tests that failed on it, or why none could run.
	Failing string
	// When is when it finished, as the caller says.
	When time.Time
}

// PackageName is the name of the outcome that says a package's
// unchanged suite could not be run, in place of a mutant's.
const PackageName = "(package)"

// PackageMutant is the mutant sum a package's broken outcome is filed
// under: the sha256 of the test key's sum and the package's directory.
func PackageMutant(sum, dir string) string {
	digest := sha256.Sum256([]byte(sum + "\x00" + PackageName + "\x00" +
		dir))
	return hex.EncodeToString(digest[:])
}

// outcomeRank is how much a state is known: a survivor outranks a kill,
// which outranks nothing known. a timeout under a package's measured
// limit is a kill: the tests noticed. a state not here is not an
// outcome.
var outcomeRank = map[string]int{
	"broken": 0, "unbuildable": 1, "killed": 1, "timed out": 1,
	"survived": 2,
}

// unknownRank is the rank of the states that decide nothing.
const unknownRank = 0

// Reusable is whether an outcome in this state stands for a later run.
// broken depends on load, and decides nothing.
func Reusable(state string) bool {
	rank, known := outcomeRank[state]
	return known && rank > unknownRank
}

// outcomeFolder is where a key's mutant outcomes are filed.
func outcomeFolder(pkg, sum string) (string, error) {
	where, err := name(pkg, sum)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(where, ending) + outcomeFolderEnding, nil
}

// outcomeName is where an outcome is filed.
func outcomeName(pkg, sum, mutant string) (string, error) {
	dir, err := outcomeFolder(pkg, sum)
	if err != nil {
		return "", err
	}
	if !isSum(mutant) {
		return "", fmt.Errorf("evidence: %q is not a sum", mutant)
	}
	return path.Join(dir, mutant+ending), nil
}

// PutOutcome files a mutant's outcome. one already filed is left as it
// is, and that is not an error, except that an outcome of a higher
// rank replaces it: a survivor over a kill, a kill over a broken one.
//
// a filed file that cannot be read is replaced.
func (store *Store) PutOutcome(made Outcome) error {
	_, err := store.FileOutcome(made)
	return err
}

// FileOutcome is PutOutcome, and says whether it wrote a file: false
// when what was filed already stands.
func (store *Store) FileOutcome(made Outcome) (bool, error) {
	where, err := outcomeName(made.Package, made.Sum, made.Mutant)
	if err != nil {
		return false, err
	}
	rank, known := outcomeRank[made.State]
	if !known {
		return false, fmt.Errorf("evidence: %q is not an outcome",
			made.State)
	}
	have, filed, err := store.GetOutcome(made.Package, made.Sum,
		made.Mutant)
	if err != nil && !IsWarning(err) {
		return false, err
	}
	if filed && outcomeRank[have.State] >= rank {
		return false, nil
	}
	raw, err := json.MarshalIndent(made, "", "\t")
	if err != nil {
		return false, err
	}
	if err := store.Ignore("results"); err != nil {
		return false, err
	}
	if filed || err != nil {
		return true, store.write(where, append(raw, '\n'))
	}
	return true, store.createGuarded(made, where, append(raw, '\n'))
}

// createGuarded files an outcome where none is, by a hard link that
// finds a file there or does not, as Put files a pass.
//
// a file another process put there between the look and the link
// stands, and is replaced only when this outcome outranks it, so a kill
// cannot land over a survivor.
func (store *Store) createGuarded(made Outcome, where string,
	raw []byte) error {
	if err := store.create(where, raw); err != nil {
		return err
	}
	now, filed, err := store.GetOutcome(made.Package, made.Sum,
		made.Mutant)
	if err != nil && !IsWarning(err) {
		return err
	}
	damaged := err != nil
	if damaged || filed && outcomeRank[now.State] < outcomeRank[made.State] {
		return store.write(where, raw)
	}
	return nil
}

// GetOutcome is the outcome filed under a key and mutant. ok is false
// when there is none; a file there that is not one is none, and the
// error is a Warning about it.
func (store *Store) GetOutcome(pkg, sum, mutant string) (Outcome, bool,
	error) {
	where, err := outcomeName(pkg, sum, mutant)
	if err != nil {
		return Outcome{}, false, err
	}
	made, err := store.readOutcome(where)
	if err == nil && (made.Package != pkg || made.Sum != sum ||
		made.Mutant != mutant) {
		err = Warning{where, "the outcome is for another key; not used"}
	}
	if err != nil {
		return Outcome{}, false, absent(err)
	}
	return made, true, nil
}

// readOutcome is the outcome in a file, or the Warning that it is not
// one.
func (store *Store) readOutcome(where string) (Outcome, error) {
	raw, err := store.plain(where)
	if err != nil {
		return Outcome{}, err
	}
	var made Outcome
	if err := json.Unmarshal(raw, &made); err != nil {
		return Outcome{}, Warning{where, "not an outcome (" +
			err.Error() + "); not used"}
	}
	if _, known := outcomeRank[made.State]; !known {
		return Outcome{}, Warning{where, fmt.Sprintf(
			"state %q is not an outcome; not used", made.State)}
	}
	return made, nil
}

// Outcomes is every outcome filed under a key, by name. files that are
// not outcomes are skipped and the error is a Warning for each, with
// the good ones still given.
func (store *Store) Outcomes(pkg, sum string) ([]Outcome, error) {
	dir, err := outcomeFolder(pkg, sum)
	if err != nil {
		return nil, err
	}
	entries, err := store.entries(dir)
	if err != nil {
		return nil, err
	}
	var found []Outcome
	var warned []error
	for _, entry := range entries {
		mutant, isOutcome := strings.CutSuffix(entry, ending)
		if !isOutcome || !isSum(mutant) {
			continue
		}
		made, ok, err := store.GetOutcome(pkg, sum, mutant)
		if err != nil {
			warned = append(warned, err)
		}
		if ok {
			found = append(found, made)
		}
	}
	slices.SortFunc(found, func(one, other Outcome) int {
		return strings.Compare(one.Name, other.Name)
	})
	return found, errors.Join(warned...)
}

// AllOutcomes is the outcomes of the package under every key it has
// any under, each carrying the key it was filed under in Sum. Outcomes
// does the reading, and its warnings are given as it gives them.
func (store *Store) AllOutcomes(pkg string) ([]Outcome, error) {
	dir, err := folder(pkg)
	if err != nil {
		return nil, err
	}
	entries, err := store.entries(dir)
	if err != nil {
		return nil, err
	}
	var all []Outcome
	var warned []error
	for _, entry := range entries {
		sum, isFolder := strings.CutSuffix(entry, outcomeFolderEnding)
		if !isFolder || !isSum(sum) {
			continue
		}
		found, err := store.Outcomes(pkg, sum)
		all = append(all, found...)
		if err != nil {
			warned = append(warned, err)
		}
	}
	return all, errors.Join(warned...)
}

// unkeyedFolder is where the outcomes that could not be keyed are
// kept, under the results, so the store's own .gitignore covers it.
const unkeyedFolder = ResultsFolder + "/unkeyed"

// unkeyedMode is the mode the file of unkeyed outcomes is made with: the
// owner reads and writes, as sys/stat.h's bits define.
const unkeyedMode = 0o600

// folderMode is the mode the folders of the store are made with, as
// stage makes them.
const folderMode = 0o755

// AppendUnkeyed adds a line to the file of the run that began at stamp,
// for an outcome that has no key to be filed under, so nothing a run
// found is lost for want of one. The file is the run's alone.
func (store *Store) AppendUnkeyed(stamp, line string) error {
	if stamp == "" || stamp != path.Base(stamp) {
		return fmt.Errorf("evidence: %q is not a stamp", stamp)
	}
	if err := store.Ignore("results"); err != nil {
		return err
	}
	if err := store.root.MkdirAll(unkeyedFolder, folderMode); err != nil {
		return err
	}
	file, err := store.root.OpenFile(path.Join(unkeyedFolder,
		stamp+".txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, unkeyedMode)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(file, line)
	return errors.Join(err, file.Close())
}
