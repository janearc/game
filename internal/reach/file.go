package reach

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/janearc/game/internal/evidence"
)

// the store's folders reach files in.
const (
	coverageFolder = "coverage"
	astFolder      = "ast"
)

// File files a collection's coverage and source under the package's
// sum, each replacing what was filed there.
func File(store *evidence.Store, cov Coverage, src Source) error {
	for folder, value := range map[string]any{
		coverageFolder: cov, astFolder: src,
	} {
		raw, err := json.MarshalIndent(value, "", "\t")
		if err == nil {
			err = store.Keep(folder, cov.Package, cov.Sum,
				append(raw, '\n'))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Newest is the package's newest coverage, by When, that has its source
// filed beside it; of equal times, the larger sum. ok is false when
// there is none. a file that does not read is an error.
func Newest(store *evidence.Store, pkg string) (Coverage, Source, bool,
	error) {
	sums, err := store.Kept(coverageFolder, pkg)
	if err != nil {
		return Coverage{}, Source{}, false, err
	}
	var best Coverage
	var bestSource Source
	var found bool
	for _, sum := range sums {
		var src Source
		err := fetch(store, astFolder, pkg, sum, &src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var cov Coverage
		if err == nil {
			err = fetch(store, coverageFolder, pkg, sum, &cov)
		}
		if err != nil {
			return Coverage{}, Source{}, false, err
		}
		if !found || !cov.When.Before(best.When) {
			best, bestSource, found = cov, src, true
		}
	}
	return best, bestSource, found, nil
}

// fetch reads one filed record into value: the package's and sum's, or
// an error saying it is not.
func fetch(store *evidence.Store, folder, pkg, sum string,
	value any) error {
	raw, err := store.Fetch(folder, pkg, sum)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, value); err != nil {
		return fmt.Errorf("reach: %s/%s/%s does not read: %w", folder,
			pkg, sum, err)
	}
	return nil
}
