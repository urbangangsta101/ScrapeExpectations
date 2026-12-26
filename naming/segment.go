package naming

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// Splitting joined-up words ("savingprivateryan" -> "saving private ryan") using how common English
// words are. Word counts: the 120,000 most frequent words of Peter Norvig's word list
// (from the Google Web Trillion Word Corpus), as packaged by the wordsegment project.

//go:embed words.txt.gz
var wordsGz []byte

var (
	wordsOnce sync.Once
	wordLog   map[string]float64 // log10 probability of each word
	wordTotal float64
	maxWord   int
	commonLog float64 // the log probability of the 30,000th most common word
)

func loadWords() {
	wordLog = map[string]float64{}
	zr, err := gzip.NewReader(bytes.NewReader(wordsGz))
	if err != nil {
		return
	}
	counts := map[string]float64{}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		w, c, ok := strings.Cut(sc.Text(), " ")
		if !ok {
			continue
		}
		n, _ := strconv.ParseFloat(c, 64)
		counts[w] = n
		wordTotal += n
		if len(w) > maxWord {
			maxWord = len(w)
		}
	}
	all := make([]float64, 0, len(counts))
	for w, n := range counts {
		wordLog[w] = math.Log10(n / wordTotal)
		all = append(all, wordLog[w])
	}
	sort.Float64s(all)
	if len(all) > 30000 {
		commonLog = all[len(all)-30000]
	}
	if len(all) > 150000 {
		knownLog = all[len(all)-150000]
	}
}

// wordScore: known words by how common they are; unknown ones get rarer the longer they are.
func wordScore(w string) float64 {
	if p, ok := wordLog[w]; ok {
		return p
	}
	return math.Log10(10/wordTotal) - float64(len(w)) // Norvig's penalty for unseen words
}

// splitWord finds the likeliest way to write s as words. With atLeastTwo, s itself isn't
// an answer (used when a joined-up name is a known "word" on the web, like "familyguy").
func splitWord(s string, atLeastTwo bool) []string {
	n := len(s)
	best := make([]float64, n+1)
	from := make([]int, n+1)
	for i := 1; i <= n; i++ {
		best[i] = math.Inf(-1)
		for j := max(0, i-maxWord-1); j < i; j++ {
			if atLeastTwo && j == 0 && i == n {
				continue
			}
			sc := best[j] + wordScore(s[j:i])
			if sc > best[i] {
				best[i], from[i] = sc, j
			}
		}
	}
	var out []string
	for i := n; i > 0; i = from[i] {
		out = append([]string{s[from[i]:i]}, out...)
	}
	return out
}

// Segment splits joined-up words in a title: "savingprivateryan" -> "saving private ryan",
// "casinoroyal 2000" -> "casino royal 2000". Words that are already separate and short
// ones are left alone. It returns the text unchanged when nothing needs splitting.
func Segment(title string) string {
	wordsOnce.Do(loadWords)
	if len(wordLog) == 0 {
		return title
	}
	fields := strings.Fields(title)
	longest := -1
	// letters and digits run together ("savingprivateryan1998") are split first
	var split []string
	for _, f := range fields {
		split = append(split, letterRuns(f)...)
	}
	fields = split
	changed := len(split) != len(strings.Fields(title))
	for i, f := range fields {
		low := strings.ToLower(f)
		if len(low) < 6 || !isLetters(low) {
			continue
		}
		if longest < 0 || len(low) > len(fields[longest]) {
			longest = i
		}
		if parts := splitWord(low, false); len(parts) > 1 {
			fields[i] = strings.Join(parts, " ")
			changed = true
		}
	}
	if !changed && longest >= 0 { // e.g. "familyguy", which the web writes as one word
		if parts := splitWord(strings.ToLower(fields[longest]), true); len(parts) > 1 && allCommon(parts) {
			fields[longest] = strings.Join(parts, " ")
			changed = true
		}
	}
	if !changed {
		return title
	}
	return strings.Join(fields, " ")
}

func isLetters(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) || r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// allCommon: every part a common word of three letters or more ("family guy", not "in cep tion").
func allCommon(ws []string) bool {
	for _, w := range ws {
		if p, ok := wordLog[w]; !ok || len(w) < 3 || p < commonLog {
			return false
		}
	}
	return true
}

// letterRuns splits "savingprivateryan1998" into "savingprivateryan" and "1998"; other words are kept whole.
func letterRuns(f string) []string {
	var out []string
	start := 0
	for i := 1; i < len(f); i++ {
		a, b := f[i-1], f[i]
		if isASCIILetter(a) != isASCIILetter(b) && (isDigit(a) || isDigit(b)) {
			out = append(out, f[start:i])
			start = i
		}
	}
	return append(out, f[start:])
}

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool       { return c >= '0' && c <= '9' }

// Correct fixes words a letter out ("godfathr" -> "godfather", "avatr" -> "avatar"): each
// word of four letters or more that isn't a known word becomes the most common word one
// letter away (added, dropped, changed or swapped). Used only when a search finds nothing.
func Correct(text string) string {
	wordsOnce.Do(loadWords)
	if len(wordLog) == 0 {
		return text
	}
	fields := strings.Fields(text)
	changed := false
	for i, f := range fields {
		low := strings.ToLower(f)
		if len(low) < 4 || !isLetters(low) {
			continue
		}
		if p, ok := wordLog[low]; ok && p >= commonLog {
			continue // a common word already
		}
		best, bestP := "", math.Inf(-1)
		if p, ok := wordLog[low]; ok {
			bestP = p + 2 // a rare but real word wins unless a fix is ~100x more common
		}
		for _, c := range edits1(low) {
			if p, ok := wordLog[c]; ok && p > bestP {
				best, bestP = c, p
			}
		}
		if best != "" {
			fields[i] = best
			changed = true
		}
	}
	if !changed {
		return text
	}
	return strings.Join(fields, " ")
}

var knownLog = math.Inf(-1) // the 150,000 most common words count as real words

// Variants gives up to max other ways to read a title when a search finds nothing close,
// each with one word a letter out: first a letter added ("casino royal" -> "battle
// royale"), as a missing letter is the commonest slip, then any other one-letter change.
// Only real words are used, commonest first.
func Variants(text string, max int) []string {
	wordsOnce.Do(loadWords)
	fields := strings.Fields(strings.ToLower(text))
	type cand struct {
		q       string
		unknown bool // the word as written isn't a real word: fix it first
		added   bool
		p       float64
	}
	var cs []cand
	seen := map[string]bool{text: true}
	for i, f := range fields {
		if len(f) < 4 || !isLetters(f) {
			continue
		}
		for _, c := range edits1(f) {
			p, ok := wordLog[c]
			if !ok || p < knownLog || c == f || len(c) < len(f) && len(f) < 6 {
				continue
			}
			nf := append([]string{}, fields...)
			nf[i] = c
			q := strings.Join(nf, " ")
			if seen[q] {
				continue
			}
			seen[q] = true
			_, known := wordLog[f]
			cs = append(cs, cand{q, !known, len(c) == len(f)+1, p})
		}
	}
	sort.SliceStable(cs, func(a, b int) bool {
		if cs[a].unknown != cs[b].unknown {
			return cs[a].unknown
		}
		if cs[a].added != cs[b].added {
			return cs[a].added
		}
		return cs[a].p > cs[b].p
	})
	var out []string
	for _, c := range cs {
		if len(out) == max {
			break
		}
		out = append(out, c.q)
	}
	return out
}

func edits1(w string) []string {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	var out []string
	for i := 0; i <= len(w); i++ {
		l, r := w[:i], w[i:]
		if r != "" {
			out = append(out, l+r[1:]) // drop
		}
		if len(r) > 1 {
			out = append(out, l+string(r[1])+string(r[0])+r[2:]) // swap
		}
		for _, c := range letters {
			if r != "" {
				out = append(out, l+string(c)+r[1:]) // change
			}
			out = append(out, l+string(c)+r) // add
		}
	}
	return out
}
