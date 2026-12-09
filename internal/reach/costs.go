package reach

import (
	"bufio"
	"encoding/json"
	"strings"
)

// event is one line of go test -json, as far as a cost needs it.
type event struct {
	Action  string
	Test    string
	Elapsed float64
}

// costs is what each test took in a plain run of its package, from
// what go test -json printed: the seconds of every test that ended
// with a pass or a fail, by name. a subtest is part of its test, and a
// line that is not an event is skipped.
func costs(printed string) map[string]float64 {
	took := make(map[string]float64)
	lines := bufio.NewScanner(strings.NewReader(printed))
	lines.Buffer(nil, len(printed)+1)
	for lines.Scan() {
		var seen event
		if json.Unmarshal(lines.Bytes(), &seen) != nil {
			continue
		}
		ended := seen.Action == "pass" || seen.Action == "fail"
		if ended && seen.Test != "" &&
			!strings.Contains(seen.Test, "/") {
			took[seen.Test] = seen.Elapsed
		}
	}
	return took
}

// plain runs the package's tests once, all together, as go test runs
// them, and gives what each took.
//
// a test costs what it costs in a normal run: run alone beside others,
// at the collection's own load, it costs several times that. a run that
// fails still says what its tests took, and one that says nothing gives
// none.
func (plan Plan) plain(run Runner, rel string) map[string]float64 {
	words := append([]string{"test", "-json", "-count=1"}, plan.Flags...)
	printed, _ := plan.with(run, plan.moduleDir(), plan.Env, "go",
		append(words, packageArg(rel))...)
	return costs(printed)
}

// priced gives each test the seconds a plain run took it. a test the
// plain run did not say keeps the seconds it took alone, which are
// more, not fewer.
func priced(tests []Test, took map[string]float64) {
	for at, test := range tests {
		if seconds, ok := took[test.Name]; ok {
			tests[at].Seconds = seconds
		}
	}
}
