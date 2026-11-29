// Package lingua detects the language of a sentence offline with lingua-go. It
// implements speech.Detector. The models are compiled into the binary; nothing is
// downloaded and no text is logged.
package lingua

import (
	"errors"
	"fmt"

	"github.com/pemistahl/lingua-go"

	"github.com/subpathdev/voice-router/internal/speech"
)

type detector struct {
	d lingua.LanguageDetector
	// codes maps lingua's languages back to the domain's.
	codes map[lingua.Language]speech.Language
}

// New builds a detector that only chooses between the given languages (at least two).
// It loads their models up front (about 20 MB each in high accuracy mode), so the
// first request isn't slow. lingua-go's detector is safe for concurrent use.
func New(languages []speech.Language) (speech.Detector, error) {
	if len(languages) < 2 {
		return nil, errors.New("lingua: name at least two languages")
	}
	codes := make(map[lingua.Language]speech.Language, len(languages))
	ll := make([]lingua.Language, 0, len(languages))
	for _, l := range languages {
		lang := lingua.GetLanguageFromIsoCode639_1(lingua.GetIsoCode639_1FromValue(l.String()))
		if lang == lingua.Unknown {
			return nil, fmt.Errorf("lingua: language %q is not supported", l)
		}
		if _, dup := codes[lang]; dup {
			continue
		}
		codes[lang] = l
		ll = append(ll, lang)
	}
	if len(ll) < 2 {
		return nil, errors.New("lingua: name at least two different languages")
	}
	d := lingua.NewLanguageDetectorBuilder().
		FromLanguages(ll...).
		WithPreloadedLanguageModels().
		Build()
	return &detector{d: d, codes: codes}, nil
}

// Detect returns the most likely language and lingua's confidence for it.
func (d *detector) Detect(text string) (speech.Guess, bool) {
	values := d.d.ComputeLanguageConfidenceValues(text)
	if len(values) == 0 || values[0].Value() == 0 {
		return speech.Guess{}, false
	}
	lang, ok := d.codes[values[0].Language()]
	if !ok {
		return speech.Guess{}, false
	}
	return speech.Guess{Language: lang, Confidence: values[0].Value()}, true
}
