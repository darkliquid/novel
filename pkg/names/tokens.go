package names

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const minDistinctiveTokenLen = 3

// NormalizeName lowercases raw, normalizes curly apostrophes, strips English
// possessives ('s), removes non-alphanumeric punctuation except spaces and
// hyphens, trims edges, and collapses whitespace.
func NormalizeName(raw string) string {
	lower := strings.ToLower(raw)
	lower = strings.NewReplacer("\u2019", "'", "\u2018", "'").Replace(lower)
	runes := []rune(lower)

	var b strings.Builder
	b.Grow(len(lower))

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\'' {
			if isPossessiveSuffix(runes, i) {
				i++ // skip the 's' following the apostrophe
			}
			continue
		}
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		}
	}

	collapsed := strings.Join(strings.Fields(b.String()), " ")
	return strings.Trim(collapsed, " -")
}

func isPossessiveSuffix(runes []rune, aposIdx int) bool {
	if aposIdx+1 >= len(runes) || runes[aposIdx+1] != 's' {
		return false
	}
	if aposIdx+2 == len(runes) {
		return true
	}
	next := runes[aposIdx+2]
	return !unicode.IsLetter(next) && !unicode.IsDigit(next)
}

// ExtractDistinctiveTokens splits NormalizeName(raw) into deduplicated tokens,
// filtering out short tokens and generic honorifics, titles, or place/business
// suffixes.
func ExtractDistinctiveTokens(raw string) []string {
	norm := NormalizeName(raw)
	if norm == "" {
		return nil
	}
	fields := strings.Fields(norm)
	out := make([]string, 0, len(fields))
	for _, tok := range fields {
		tok = strings.Trim(tok, "-")
		if utf8.RuneCountInString(tok) < minDistinctiveTokenLen {
			continue
		}
		if isGenericNameToken(tok) {
			continue
		}
		if slices.Contains(out, tok) {
			continue
		}
		out = append(out, tok)
	}
	return out
}

func isGenericNameToken(tok string) bool {
	switch tok {
	case "the", "and", "for", "from", "with", "old", "new", "great", "grand",
		"little", "upper", "lower", "high", "low":
		return true
	case "mr", "mrs", "ms", "miss", "dr", "sir", "madam", "madame", "lady", "lord",
		"duke", "duchess", "baron", "count", "king", "queen", "prince", "princess",
		"inspector", "detective", "sergeant", "sgt", "lieutenant", "captain", "capt",
		"major", "colonel", "general", "admiral", "officer", "constable", "chief",
		"sheriff", "marshal", "mayor", "governor", "senator", "judge", "justice",
		"professor", "prof", "doctor", "father", "mother", "brother", "sister",
		"reverend", "rev", "saint", "master", "mistress", "agent", "director", "commander":
		return true
	case "street", "str", "road", "avenue", "ave", "boulevard", "blvd", "lane", "drive",
		"way", "place", "court", "square", "plaza", "alley", "row", "terrace", "park",
		"garden", "gardens", "district", "ward", "quarter", "sector", "zone", "city",
		"town", "village", "county", "port", "harbor", "harbour", "bay", "cove", "dock",
		"docks", "pier", "wharf", "station", "bridge", "tower", "gate", "wall", "hall",
		"manor", "estate", "castle", "fort", "keep", "island", "isle", "hill", "hills",
		"mount", "mountain", "valley", "river", "lake", "forest", "woods", "wood",
		"ridge", "creek", "point", "heights":
		return true
	case "cafe", "coffee", "diner", "bar", "pub", "tavern", "inn", "hotel", "motel",
		"lodge", "shop", "store", "market", "bakery", "pharmacy", "apothecary", "clinic",
		"hospital", "bank", "office", "agency", "bureau", "corp", "corporation", "inc",
		"llc", "ltd", "company", "guild", "order", "society", "club", "house", "home",
		"church", "chapel", "temple", "abbey", "library", "school", "academy", "college",
		"university", "museum", "theater", "theatre", "cinema", "studio", "works",
		"factory", "mill", "foundry", "press", "books", "records", "motors", "trading",
		"shipping", "security", "services", "industries", "enterprises", "group",
		"syndicate", "council", "ministry", "department", "division", "precinct",
		"headquarters":
		return true
	case "north", "south", "east", "west", "northern", "southern", "eastern", "western",
		"central":
		return true
	default:
		return false
	}
}
