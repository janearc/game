package repo_test

import (
	"slices"
	"strings"
	"testing"
)

func TestBlobBatchReadsOnceAndPreservesBytes(t *testing.T) {
	work, runner := mocked(t)
	first, second := strings.Repeat("a", 40), strings.Repeat("b", 40)
	runner.EXPECT().Run("/work", first+"\n"+second+"\n", nil,
		[]string{"cat-file", "--batch"}).
		Return(first+" blob 4\none\n\n"+second+" blob 5\n two \n", nil)
	bodies, err := work.BlobBatch([]string{first, second})
	if err != nil || !slices.Equal(bodies, []string{"one\n", " two "}) {
		t.Fatalf("batch bodies %q, %v", bodies, err)
	}
}

func TestBlobBatchRefusesMalformedIDsBeforeCallingGit(t *testing.T) {
	work, _ := mocked(t)
	if _, err := work.BlobBatch([]string{"HEAD\nmalicious"}); err == nil {
		t.Fatal("accepted a non-object request")
	}
}

func TestBlobBatchRefusesInvalidAnswers(t *testing.T) {
	id := strings.Repeat("a", 40)
	for _, answer := range []string{
		id + " blob -1\n",
		id + " tree 0\n\n",
		id + " blob 5\nx\n",
		id + " blob 0\n\nextra",
	} {
		t.Run(answer, func(t *testing.T) {
			work, runner := mocked(t)
			runner.EXPECT().Run("/work", id+"\n", nil,
				[]string{"cat-file", "--batch"}).Return(answer, nil)
			if _, err := work.BlobBatch([]string{id}); err == nil {
				t.Fatal("accepted an invalid batch answer")
			}
		})
	}
}
