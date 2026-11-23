package sweep_test

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sweep"
)

// the never-words in these tests are made up, as the brief asks: no real
// one is written anywhere, and these are nobody's.
var madeUp = []string{"zorblax", "Quinta Veltrane", "ada mira lovelock"}

func bakedFrom(
	test failer, salt string, list []string,
) sweep.Never {
	test.Helper()
	body, err := sweep.Bake(salt, list)
	if err != nil {
		test.Fatal(err)
	}
	return sweep.Baked(fstest.MapFS{"never/hashes": {Data: []byte(body)}})
}

// a word, a name of two and a name of three are each found, whatever
// their case and whatever stands between their words.
func TestAFoundNeverWord(t *testing.T) {
	never := bakedFrom(t, "a-salt", madeUp)
	for _, text := range []string{
		"hello, Zorblax!",
		"by quinta\nveltrane, in the margin",
		"written for ADA_MIRA_LOVELOCK",
	} {
		if !foundIn(t, never, text) {
			t.Errorf("a never-word was missed in %q", text)
		}
	}
}

// a never-word is matched as whole words: one inside a longer word, half
// a name, or the words of a name apart, are not it.
func TestWhatIsNotANeverWord(t *testing.T) {
	never := bakedFrom(t, "a-salt", madeUp)
	for _, text := range []string{
		"zorblaxian lore",
		"quinta alone",
		"veltrane, then quinta",
		"ada mira, and later lovelock",
	} {
		if foundIn(t, never, text) {
			t.Errorf("%q was taken for a never-word", text)
		}
	}
	if foundIn(t, sweep.Never{}, "zorblax") {
		t.Error("a game with no never-words found one")
	}
}

// hashesOnly is the baked file past its salt line.
func hashesOnly(baked string) string {
	_, hashes, _ := strings.Cut(baked, "\n")
	return hashes
}

// the baked file holds a salt and hashes and none of the words, and the
// same list and salt bake the same bytes in any order, so the same
// sources build the same binary; another salt bakes other hashes.
func TestBakingKeepsNoWord(t *testing.T) {
	body, err := sweep.Bake("a-salt", madeUp)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range madeUp {
		for _, word := range strings.Fields(strings.ToLower(entry)) {
			if strings.Contains(strings.ToLower(body), word) {
				t.Errorf("the baked file carries %q", word)
			}
		}
	}
	if !strings.HasPrefix(body, "salt a-salt\n") ||
		strings.Count(body, "\n") != count.Next(len(madeUp)) {
		t.Errorf("not a salt and one hash a word:\n%s", body)
	}
	again, _ := sweep.Bake("a-salt", madeUp)
	turned := slices.Clone(madeUp)
	slices.Reverse(turned)
	reversed, _ := sweep.Bake("a-salt", turned)
	other, _ := sweep.Bake("b-salt", madeUp)
	if again != body || reversed != body ||
		hashesOnly(other) == hashesOnly(body) {
		t.Error("baking is not the same bytes for the same list and " +
			"salt in any order, or is the same for another salt")
	}
}

// an entry the sweep could never find is refused, by its place and
// never by its words.
func TestBakingRefusesTooLongAName(t *testing.T) {
	_, err := sweep.Bake("a-salt", []string{"zorblax", "one two three four"})
	if err == nil {
		t.Fatal("a four-word never-word was baked")
	}
	if !strings.Contains(err.Error(), "never-word 2") ||
		strings.Contains(err.Error(), "three four") {
		t.Errorf("the refusal should name the place and no word: %v", err)
	}
	if _, err := sweep.Bake("a-salt", []string{"..."}); err == nil {
		t.Error("an entry with no words was baked")
	}
}

// a hit says a never-word was there and never which.
func TestAHitNamesNoWord(t *testing.T) {
	never := bakedFrom(t, "a-salt", madeUp)
	hits, err := sweep.Tree(treeFixture(t, map[string]string{
		"subject.txt": "thanks, zorblax"}), "HEAD", never, "", nil)
	if err != nil || len(hits) != count.One ||
		!strings.HasPrefix(hits[count.First].String(), neverKind) ||
		strings.Contains(hits[count.First].String(), "zorblax") {
		t.Errorf("not one hit that names no word: %v", hits)
	}
}

// foundIn is whether sweeping the text as a file of its own is hit for a
// never-word.
func foundIn(t *testing.T, never sweep.Never, text string) bool {
	t.Helper()
	got := proseKinds(t, never, text)[count.First]
	return strings.Contains(got, neverKind)
}

// Unicode letters, digits and punctuation follow the same whole-word rules
// for one-, two- and three-word entries.
func TestNeverWordsInUnicodeText(t *testing.T) {
	never := bakedFrom(t, "salt", []string{"éclair", "東京 42", "ångström βeta 7"})
	for _, text := range []string{"ÉCLAIR!", "東京—42", "ÅNGSTRÖM_ΒETA\n7"} {
		if !foundIn(t, never, text) {
			t.Errorf("missed %q", text)
		}
	}
	for _, text := range []string{"éclairerie", "東京43", "ångström beta 7", "東京 alone 42"} {
		if foundIn(t, never, text) {
			t.Errorf("unexpected hit in %q", text)
		}
	}
}

// One bad hash invalidates the whole list: release must not mistake a
// partially corrupt list for complete protection.
func TestMalformedBakedHashesInvalidateTheWholeList(t *testing.T) {
	valid, err := sweep.Bake("salt", []string{"zorblax"})
	if err != nil {
		t.Fatal(err)
	}
	_, digest, _ := strings.Cut(valid, "\n")
	digest = strings.TrimSpace(digest)
	for name, body := range map[string]string{
		"invalid only":     "salt salt\nnot-a-hash\n",
		"mixed":            valid + "broken\n",
		"uppercase":        "salt salt\n" + strings.ToUpper(digest) + "\n",
		"nonhex":           "salt salt\n" + strings.Repeat("z", 64) + "\n",
		"short":            "salt salt\n" + digest[:63] + "\n",
		"missing header":   "salty salt\n" + digest + "\n",
		"blank line":       valid + "\n",
		"no final newline": strings.TrimSuffix(valid, "\n"),
		"CRLF":             strings.ReplaceAll(valid, "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			never := sweep.Baked(fstest.MapFS{"never/hashes": {Data: []byte(body)}})
			if !never.Empty() {
				t.Errorf("%s was accepted", name)
			}
			if foundIn(t, never, "zorblax") {
				t.Errorf("%s retained a partial list", name)
			}
		})
	}
	good := sweep.Baked(fstest.MapFS{"never/hashes": {Data: []byte(valid)}})
	if good.Empty() || !foundIn(t, good, "ZORBLAX") {
		t.Error("a valid baked list did not match")
	}
}

func TestBakeRefusesSaltWithLineBreaks(t *testing.T) {
	for _, salt := range []string{"one\ntwo", "one\rtwo"} {
		if _, err := sweep.Bake(salt, []string{"zorblax"}); err == nil {
			t.Errorf("accepted a salt with a line break")
		}
	}
}

// A long word grows the scan buffer. Later matches and long phrases must
// still hash with the original salt, including an empty salt.
func TestNeverWordsAfterBufferGrowthAndWithEmptySalt(t *testing.T) {
	long := strings.Repeat("z", 90)
	for _, salt := range []string{"", " salt with edges "} {
		never := bakedFrom(t, salt, []string{"zorblax", long + " ending", long + " two three"})
		for _, text := range []string{long + " unrelated zorblax", long + " ending", long + " two three"} {
			if !foundIn(t, never, text) {
				t.Errorf("salt %q missed %q", salt, text)
			}
		}
	}
}
