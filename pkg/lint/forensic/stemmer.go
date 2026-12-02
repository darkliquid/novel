package forensic

import (
	"fmt"
	"slices"
	"strings"

	"github.com/blevesearch/snowballstem"
	"github.com/blevesearch/snowballstem/arabic"
	"github.com/blevesearch/snowballstem/danish"
	"github.com/blevesearch/snowballstem/dutch"
	"github.com/blevesearch/snowballstem/english"
	"github.com/blevesearch/snowballstem/finnish"
	"github.com/blevesearch/snowballstem/french"
	"github.com/blevesearch/snowballstem/german"
	"github.com/blevesearch/snowballstem/hungarian"
	"github.com/blevesearch/snowballstem/irish"
	"github.com/blevesearch/snowballstem/italian"
	"github.com/blevesearch/snowballstem/norwegian"
	"github.com/blevesearch/snowballstem/porter"
	"github.com/blevesearch/snowballstem/portuguese"
	"github.com/blevesearch/snowballstem/romanian"
	"github.com/blevesearch/snowballstem/russian"
	"github.com/blevesearch/snowballstem/spanish"
	"github.com/blevesearch/snowballstem/swedish"
	"github.com/blevesearch/snowballstem/tamil"
	"github.com/blevesearch/snowballstem/turkish"
)

const stemmerNone = "none"

type stemFunc func(*snowballstem.Env) bool

// Normalizer stems tokens using a Snowball algorithm plus an optional irregular lemma table.
type Normalizer struct {
	name      string
	fn        stemFunc
	irregular map[string]string
}

// NewNormalizer builds a thread-safe morphological normalizer for the named Snowball stemmer
// (or "none" for lowercased passthrough) combined with irregular lemma overrides.
func NewNormalizer(stemmerName string, irregular map[string]string) (*Normalizer, error) {
	key := strings.ToLower(strings.TrimSpace(stemmerName))
	if key == "" {
		key = stemmerNone
	}
	fn, canonical, ok := lookupStemmer(key)
	if !ok {
		return nil, fmt.Errorf("forensic: unknown stemmer %q (supported: %s)",
			stemmerName, strings.Join(SupportedStemmers(), ", "))
	}
	irr := make(map[string]string, len(irregular))
	for k, v := range irregular {
		lk := strings.ToLower(strings.TrimSpace(k))
		lv := strings.ToLower(strings.TrimSpace(v))
		if lk != "" && lv != "" {
			irr[lk] = lv
		}
	}
	return &Normalizer{
		name:      canonical,
		fn:        fn,
		irregular: irr,
	}, nil
}

// Name returns the canonical resolved stemmer identifier.
func (n *Normalizer) Name() string {
	return n.name
}

// Stem normalizes a single word: lowercases, checks irregular lemma overrides,
// and applies the configured Snowball stemmer.
func (n *Normalizer) Stem(word string) string {
	lw := strings.ToLower(strings.TrimSpace(word))
	if lw == "" {
		return ""
	}
	if mapped, ok := n.irregular[lw]; ok {
		lw = mapped
	}
	if n.fn == nil {
		return lw
	}
	env := snowballstem.NewEnv(lw)
	n.fn(env)
	return env.Current()
}

// SupportedStemmers returns the sorted list of canonical Snowball stemmer names.
func SupportedStemmers() []string {
	list := []string{
		"arabic", "danish", "dutch", "english", "finnish", "french", "german",
		"hungarian", "irish", "italian", stemmerNone, "norwegian", "porter",
		"portuguese", "romanian", "russian", "spanish", "swedish", "tamil", "turkish",
	}
	slices.Sort(list)
	return list
}

func lookupStemmer(name string) (stemFunc, string, bool) {
	switch name {
	case stemmerNone:
		return nil, stemmerNone, true
	case "ar", "arabic":
		return arabic.Stem, "arabic", true
	case "da", "danish":
		return danish.Stem, "danish", true
	case "nl", "dutch":
		return dutch.Stem, "dutch", true
	case "en", "english":
		return english.Stem, "english", true
	case "fi", "finnish":
		return finnish.Stem, "finnish", true
	case "fr", "french":
		return french.Stem, "french", true
	case "de", "german":
		return german.Stem, "german", true
	case "hu", "hungarian":
		return hungarian.Stem, "hungarian", true
	case "ga", "irish":
		return irish.Stem, "irish", true
	case "it", "italian":
		return italian.Stem, "italian", true
	case "no", "nb", "nn", "norwegian":
		return norwegian.Stem, "norwegian", true
	case "porter":
		return porter.Stem, "porter", true
	case "pt", "portuguese":
		return portuguese.Stem, "portuguese", true
	case "ro", "romanian":
		return romanian.Stem, "romanian", true
	case "ru", "russian":
		return russian.Stem, "russian", true
	case "es", "spanish":
		return spanish.Stem, "spanish", true
	case "sv", "swedish":
		return swedish.Stem, "swedish", true
	case "ta", "tamil":
		return tamil.Stem, "tamil", true
	case "tr", "turkish":
		return turkish.Stem, "turkish", true
	default:
		return nil, "", false
	}
}
