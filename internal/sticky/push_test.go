package sticky_test

import (
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sticky"
)

type waitingPush struct {
	repo.Runner
	ready chan<- string
	run   <-chan struct{}
}

func (r waitingPush) Run(dir, input string, env, args []string) (string, error) {
	if args[0] == "push" {
		r.ready <- dir
		<-r.run
	}
	return r.Runner.Run(dir, input, env, args)
}

func TestCompetingBranchesPublishOneClaim(t *testing.T) {
	a, b, road := fixture(t)
	clones := []repo.Repo{a, b}
	branches := []string{"first", "second"}
	for i, clone := range clones {
		onBranch(t, clone, branches[i])
		if _, err := sticky.Stick(clone, road, branches[i]); err != nil {
			t.Fatal(err)
		}
	}
	arrived := make(chan string, 2)
	proceed := make(chan struct{})
	defer func() {
		select {
		case <-proceed:
		default:
			close(proceed)
		}
	}()
	type result struct {
		i   int
		err error
	}
	done := make(chan result, 2)
	for i, clone := range clones {
		go func() {
			r := repo.At(clone.Dir(), waitingPush{clone.Runner(), arrived, proceed})
			_, err := sticky.Push(r, road, branches[i])
			done <- result{i, err}
		}()
	}
	for range clones {
		select {
		case <-arrived:
		case early := <-done:
			t.Fatalf("before push: %v", early.err)
		}
	}
	close(proceed)
	won, lost := -1, -1
	for range clones {
		one := <-done
		if one.err != nil {
			lost = one.i
		} else {
			won = one.i
		}
	}
	if won < 0 || lost < 0 {
		t.Fatal("both transactions had the same result")
	}
	if heads := git(t, a.Dir(), "ls-remote", "--heads", road); strings.Contains(heads, "refs/heads/"+branches[lost]) {
		t.Fatalf("losing branch published: %s", heads)
	}
	if _, err := sticky.Push(clones[lost], road, branches[lost]); err == nil {
		t.Fatal("competing retry succeeded")
	}
	if _, err := sticky.Unstick(clones[won]); err != nil {
		t.Fatal(err)
	}
	if _, err := sticky.Push(clones[won], road, branches[won]); err != nil {
		t.Fatal(err)
	}
	if _, err := sticky.Push(clones[lost], road, branches[lost]); err != nil {
		t.Fatal(err)
	}
}

type scanCommands struct {
	repo.Runner
	fetches int
	batches int
}

func (r *scanCommands) Run(dir, input string, env, args []string) (string, error) {
	switch args[0] {
	case "fetch":
		r.fetches++
	case "cat-file":
		if strings.HasPrefix(args[1], "--batch-check") {
			r.batches++
		}
	}
	return r.Runner.Run(dir, input, env, args)
}

func TestClaimInspectsManyBranchTipsInOneFetch(t *testing.T) {
	one, _, road := fixture(t)
	tip := strings.TrimSpace(git(t, road, "rev-parse", "HEAD"))
	var refs strings.Builder
	for _, name := range []string{"a", "b", "c", "d"} {
		refs.WriteString("create refs/heads/" + name + " " + tip + "\n")
	}
	if _, err := repo.At(road, repo.Exec()).GitIn(refs.String(), "update-ref", "--stdin"); err != nil {
		t.Fatal(err)
	}
	onBranch(t, one, "work")
	scan := &scanCommands{Runner: one.Runner()}
	if _, err := sticky.Stick(repo.At(one.Dir(), scan), road, "ada"); err != nil {
		t.Fatal(err)
	}
	if scan.fetches != 1 || scan.batches != 1 {
		t.Fatalf("fetches=%d inspection batches=%d", scan.fetches, scan.batches)
	}
}
