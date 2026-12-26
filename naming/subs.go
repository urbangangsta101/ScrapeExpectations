package naming

import (
	"regexp"
	"strings"
)

var reTok = regexp.MustCompile(`[a-z0-9]+`)

// Tokens splits a name into lower-case words and numbers: "Evil.Dead_(1981)" -> howling 1981.
// Words run together are split where the case or letters/digits change:
// "District9_EnglishSubs" -> district 9 english subs.
func Tokens(s string) []string {
	s = reCamel.ReplaceAllString(s, "$1 $2")
	s = reLetterDigit.ReplaceAllString(s, "$1 $2")
	s = reDigitLetter.ReplaceAllString(s, "$1 $2")
	return reTok.FindAllString(strings.ToLower(s), -1)
}

var (
	reCamel       = regexp.MustCompile(`([a-z])([A-Z])`)
	reLetterDigit = regexp.MustCompile(`([A-Za-z])([0-9])`)
	reDigitLetter = regexp.MustCompile(`([0-9])([A-Za-z]{3,})`) // "2english" but not "1080p" or "5th"
)

// language words and codes found in subtitle names, mapped to the short codes Plex reads
var subLang = map[string]string{}

func init() {
	add := func(code string, words ...string) {
		for _, w := range words {
			subLang[w] = code
		}
	}
	add("en", "en", "eng", "english")
	add("fr", "fr", "fre", "fra", "french", "francais")
	add("de", "de", "ger", "deu", "german", "deutsch")
	add("es", "es", "spa", "spanish", "espanol", "castellano", "latino")
	add("it", "it", "ita", "italian", "italiano")
	add("pt", "pt", "por", "portuguese", "portugues")
	add("pt-BR", "brazilian", "ptbr", "pob")
	add("nl", "nl", "dut", "nld", "dutch", "nederlands")
	add("sv", "sv", "swe", "swedish", "svenska")
	add("no", "no", "nor", "nob", "nb", "norwegian", "norsk")
	add("da", "da", "dan", "danish", "dansk")
	add("fi", "fi", "fin", "finnish", "suomi")
	add("pl", "pl", "pol", "polish", "polski")
	add("ru", "ru", "rus", "russian")
	add("uk", "ukr", "ukrainian")
	add("ja", "ja", "jpn", "jp", "japanese")
	add("zh", "zh", "chi", "zho", "chinese", "chs", "cht", "mandarin", "cantonese")
	add("ko", "ko", "kor", "korean")
	add("ar", "ar", "ara", "arabic")
	add("he", "he", "heb", "hebrew")
	add("el", "el", "gre", "ell", "greek")
	add("tr", "tr", "tur", "turkish")
	add("cs", "cs", "cze", "ces", "czech")
	add("sk", "slo", "slk", "slovak")
	add("sl", "slv", "slovenian", "slovene")
	add("hu", "hu", "hun", "hungarian")
	add("ro", "ro", "rum", "ron", "romanian")
	add("bg", "bg", "bul", "bulgarian")
	add("hr", "hr", "hrv", "croatian")
	add("sr", "srp", "serbian")
	add("th", "th", "tha", "thai")
	add("vi", "vie", "vietnamese")
	add("id", "ind", "indonesian")
	add("ms", "may", "msa", "malay")
	add("fa", "per", "fas", "persian", "farsi")
	add("is", "ice", "isl", "icelandic")
	add("et", "est", "estonian")
	add("lv", "lav", "latvian")
	add("lt", "lit", "lithuanian")
	add("hi", "hin", "hindi")
	add("ta", "tam", "tamil")
	add("bn", "ben", "bengali")
}

var subFlags = map[string]string{"forced": "forced", "sdh": "sdh", "cc": "cc", "hearing": "sdh", "impaired": "sdh", "deaf": "sdh"}

func hasPrefix(toks, p []string) bool {
	if len(p) == 0 || len(p) > len(toks) {
		return false
	}
	for i := range p {
		if toks[i] != p[i] {
			return false
		}
	}
	return true
}

// SubtitleSuffix reads a subtitle file name (without extension) and returns the part to
// keep after the movie's name, such as "en", "en.forced" or "fr.sdh". Words that belong
// to the movie's own name are skipped first: prefixes holds the ways that name can be
// written (the video's old file name, the title with and without "The"...), so the
// "english" in johnny.english.fr is read as part of the title, not as a language.
func SubtitleSuffix(stem string, prefixes [][]string) string {
	s, _ := SubtitleSuffixLen(stem, prefixes)
	return s
}

// SubtitleSuffixLen is SubtitleSuffix, also returning how many words of the name matched
// the movie's name (more means the file is more clearly this movie's subtitle).
func SubtitleSuffixLen(stem string, prefixes [][]string) (string, int) {
	toks := Tokens(stem)
	best := 0
	for _, p := range prefixes {
		if n := prefixLen(toks, p); n > best {
			best = n
		}
	}
	rest := toks[best:]
	lang := ""
	var flags []string
	addFlag := func(f string) {
		for _, x := range flags {
			if x == f {
				return
			}
		}
		flags = append(flags, f)
	}
	sawHI := false
	weak := false // the language so far is only a two-letter code
	for i := 0; i < len(rest); i++ {
		t := rest[i]
		switch {
		case t == "pt" && i+1 < len(rest) && rest[i+1] == "br":
			if lang == "" {
				lang = "pt-BR"
			}
			i++
		case t == "hi": // "hearing impaired" next to a language; Hindi on its own
			sawHI = true
		case subFlags[t] != "":
			addFlag(subFlags[t])
		case subLang[t] != "":
			// a language spelt out ("english", "eng") beats a two-letter code, which is often
			// a word of the title ("No Country for Old Men english subs" is English, not Norwegian)
			if lang == "" || weak && len(t) > 2 {
				lang, weak = subLang[t], len(t) <= 2
			}
		case subLang[trimSubWord(t)] != "": // "englishsubs"
			if lang == "" || weak {
				lang, weak = subLang[trimSubWord(t)], false
			}
		}
	}
	if sawHI {
		if lang == "" {
			lang = "hi"
		} else {
			addFlag("sdh")
		}
	}
	parts := []string{}
	if lang != "" {
		parts = append(parts, lang)
	}
	return strings.Join(append(parts, flags...), "."), best
}

// prefixLen says how many of toks spell out the name p, ignoring how it's split:
// "district9 ..." and "district 9 ..." both begin with "district 9". 0 when they don't.
func prefixLen(toks, p []string) int {
	if len(p) == 0 {
		return 0
	}
	target := strings.Join(p, "")
	acc := ""
	for k, t := range toks {
		acc += t
		if acc == target {
			return k + 1
		}
		if len(acc) >= len(target) || !strings.HasPrefix(target, acc) {
			return 0
		}
	}
	return 0
}

// TitleMatch says how many words of a subtitle's name spell out one of the names.
func TitleMatch(stem string, names [][]string) int {
	toks := Tokens(stem)
	best := 0
	for _, p := range names {
		if n := prefixLen(toks, p); n > best {
			best = n
		}
	}
	return best
}

// trimSubWord takes "subs", "sub", "subtitles" off the end of a word run together with it.
func trimSubWord(t string) string {
	for _, s := range []string{"subtitles", "subtitle", "subtitulos", "subs", "sub"} {
		if strings.HasSuffix(t, s) && len(t) > len(s)+1 {
			return strings.TrimSuffix(t, s)
		}
	}
	return t
}
