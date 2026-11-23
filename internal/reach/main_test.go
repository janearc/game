package reach_test

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// longest is how long the whole of this package's tests may take; they
// take a second or two.
const longest = 30 * time.Second

// TestMain ends the run, failed, if it goes on past longest. a change
// to the scanner of a file that makes it never reach the end of the
// file makes every test that reads a file wait for ever, and a run that
// does not end tells no one which test failed. one that ends says so.
func TestMain(m *testing.M) {
	over := time.AfterFunc(longest, func() {
		fmt.Fprintf(os.Stderr, "FAIL: the tests of reach did not end "+
			"in %v: something reading a file does not come to its end\n",
			longest)
		os.Exit(1)
	})
	code := m.Run()
	over.Stop()
	os.Exit(code)
}
