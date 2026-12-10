package enrich

import (
	"strings"
	"sync"

	"github.com/pemistahl/lingua-go"

	"app/internal/ai"
)

// detector knows the languages our sources write in and their neighbours.
// Low accuracy mode reads trigrams only: enough for article-length texts,
// and a fraction of the memory.
var detector = sync.OnceValue(func() lingua.LanguageDetector {
	return lingua.NewLanguageDetectorBuilder().
		FromLanguages(lingua.German, lingua.English, lingua.French, lingua.Spanish, lingua.Italian,
			lingua.Dutch, lingua.Portuguese, lingua.Polish, lingua.Swedish, lingua.Danish,
			lingua.Bokmal, lingua.Finnish, lingua.Czech, lingua.Turkish, lingua.Russian, lingua.Ukrainian).
		WithLowAccuracyMode().
		WithMinimumRelativeDistance(0.05).
		Build()
})

// DetectLanguage returns the ISO 639-1 code of text's language, or "" when
// it can't tell.
func DetectLanguage(text string) string {
	text, _ = ai.Trim(text, 4000)
	language, ok := detector().DetectLanguageOf(text)
	if !ok {
		return ""
	}
	code := strings.ToLower(language.IsoCode639_1().String())
	if code == "nb" {
		return "no"
	}

	return code
}
