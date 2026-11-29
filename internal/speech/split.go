package speech

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// abbreviations end with a dot but don't end a sentence (compared in lower case,
// without the final dot). Single letters ("z." in "z. B.", initials) are handled apart.
var abbreviations = map[string]bool{
	// German
	"z.b": true, "d.h": true, "u.a": true, "bzw": true, "ca": true, "usw": true,
	"nr": true, "vgl": true, "evtl": true, "ggf": true, "inkl": true, "zzgl": true,
	"str": true, "dr": true, "prof": true,
	// English
	"e.g": true, "i.e": true, "vs": true, "mr": true, "mrs": true, "ms": true,
	"st": true, "approx": true,
}

// splitSentences cuts text into sentences. A sentence ends at ".", "!", "?" or "…"
// followed by white space (closing quotes and brackets stay with it), or at a line
// break. A dot after a known abbreviation or a single letter doesn't end one, and a
// dot inside a number ("3.5") or a name ("example.com") never does, because no space
// follows. Pieces without any letter ("1.", "–") are joined to the next sentence, so a
// list number is read with its item. The pieces keep their text, trimmed.
func splitSentences(text string) []string {
	var raw []string
	start := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		end := i + size
		switch r {
		case '\n':
			raw = append(raw, text[start:i])
			start = end
		case '.', '!', '?', '…':
			// Take repeated marks and closing quotes or brackets with the sentence.
			for end < len(text) {
				r2, s2 := utf8.DecodeRuneInString(text[end:])
				if !strings.ContainsRune(".!?…\"'”’»)]", r2) {
					break
				}
				end += s2
			}
			next, _ := utf8.DecodeRuneInString(text[end:])
			atEnd := end == len(text)
			abbreviation := r == '.' && isAbbreviation(text[start:i])
			if (atEnd || unicode.IsSpace(next)) && !abbreviation {
				raw = append(raw, text[start:end])
				start = end
			}
		}
		i = end
	}
	raw = append(raw, text[start:])

	var out []string
	pending := ""
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if pending != "" {
			s = pending + " " + s
			pending = ""
		}
		if !hasLetter(s) {
			pending = s
			continue
		}
		out = append(out, s)
	}
	if pending != "" {
		if len(out) == 0 {
			out = append(out, pending)
		} else {
			out[len(out)-1] += " " + pending
		}
	}
	return out
}

// isAbbreviation reports whether the word right before a dot (the end of before) is a
// known abbreviation or a single letter.
func isAbbreviation(before string) bool {
	word := before[strings.LastIndexFunc(before, unicode.IsSpace)+1:]
	word = strings.TrimLeft(word, "\"'“„‚‘«([")
	if utf8.RuneCountInString(word) == 1 {
		r, _ := utf8.DecodeRuneInString(word)
		return unicode.IsLetter(r)
	}
	return abbreviations[strings.ToLower(word)]
}

func hasLetter(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

// countWords counts the words with at least one letter.
func countWords(s string) int {
	n := 0
	for _, f := range strings.Fields(s) {
		if hasLetter(f) {
			n++
		}
	}
	return n
}
