package edittools

import (
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
)

const (
	defaultDewatermarkNGramLen       = 5
	defaultDewatermarkTargetCoverage = 0.85
	defaultDewatermarkIntensity      = 0.35
	minSentenceWordsForSplit         = 8
	minClauseWordsForRestructure     = 3
	minWordsForWindow                = 2
	pairSeedMultiplier               = 0x9e3779b97f4a7c15
)

type dewatermarkLexicon struct {
	synonymGroups       [][]string
	synonymIndex        map[string][]int
	contractions        [][2]string
	contractionForward  map[string]string
	contractionReverse  map[string]string
	discourseMap        map[string][]string
	redundantFillers    map[string]bool
	cognitiveVerbs      map[string]bool
	mobileAdverbs       map[string]bool
	subordinators       map[string]bool
	subordinatorList    []string
	cognitiveVerbList   []string
	redundantFillerList []string
	symmetricPairs      map[string]bool
	sentenceOpeners     []string
}

func newDewatermarkLexicon() *dewatermarkLexicon {
	lex := &dewatermarkLexicon{
		synonymGroups:       buildSynonymGroups(),
		synonymIndex:        make(map[string][]int),
		contractions:        buildContractionPairs(),
		contractionForward:  make(map[string]string),
		contractionReverse:  make(map[string]string),
		discourseMap:        buildDiscourseMap(),
		redundantFillers:    buildRedundantFillers(),
		cognitiveVerbs:      buildCognitiveVerbs(),
		mobileAdverbs:       buildMobileAdverbs(),
		subordinators:       buildSubordinators(),
		subordinatorList:    sortedMapKeys(buildSubordinators()),
		cognitiveVerbList:   sortedMapKeys(buildCognitiveVerbs()),
		redundantFillerList: sortedMapKeys(buildRedundantFillers()),
		symmetricPairs:      buildSymmetricPairs(),
		sentenceOpeners:     []string{"Still,", "Then,", "Indeed,", "In fact,", "Even so,"},
	}
	for idx, group := range lex.synonymGroups {
		for _, w := range group {
			lex.synonymIndex[w] = append(lex.synonymIndex[w], idx)
		}
	}
	for _, pair := range lex.contractions {
		lex.contractionForward[pair[0]] = pair[1]
		lex.contractionReverse[pair[1]] = pair[0]
	}
	return lex
}

func sortedMapKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k, ok := range m {
		if ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func buildSynonymGroups() [][]string {
	return [][]string{
		{"big", "large", "huge", "massive", "vast"},
		{"small", "tiny", "little", "compact", "slight"},
		{"good", "fine", "great", "solid", "worthy"},
		{"bad", "poor", "grim", "bleak", "harsh"},
		{"happy", "glad", "pleased", "content", "cheerful"},
		{"sad", "unhappy", "sorrowful", "gloomy", "downcast"},
		{"fast", "quick", "rapid", "swift", "brisk"},
		{"slow", "gradual", "unhurried", "leisurely", "steady"},
		{"important", "significant", "crucial", "vital", "essential"},
		{"interesting", "fascinating", "intriguing", "engaging", "compelling"},
		{"beautiful", "lovely", "striking", "graceful", "handsome"},
		{"difficult", "hard", "challenging", "tough", "demanding"},
		{"easy", "simple", "straightforward", "effortless", "uncomplicated"},
		{"help", "assist", "aid", "support"},
		{"use", "employ", "apply", "utilize"},
		{"make", "create", "craft", "form", "build"},
		{"show", "reveal", "display", "expose", "present"},
		{"think", "believe", "consider", "suppose", "reckon"},
		{"say", "state", "remark", "note", "declare"},
		{"get", "obtain", "acquire", "receive", "gain"},
		{"look", "glance", "gaze", "peer", "stare"},
		{"walk", "stride", "stroll", "step", "pace"},
		{"run", "sprint", "dash", "bolt", "rush"},
		{"ask", "inquire", "question", "query"},
		{"answer", "reply", "respond", "return"},
		{"begin", "start", "commence", "open"},
		{"end", "finish", "conclude", "close"},
		{"keep", "hold", "retain", "preserve"},
		{"leave", "depart", "exit", "abandon"},
		{"watch", "observe", "study", "monitor"},
		{"bright", "vivid", "radiant", "luminous", "clear"},
		{"dark", "dim", "shadowy", "murky", "dusky"},
		{"cold", "chilly", "icy", "frigid", "frosty"},
		{"warm", "mild", "balmy", "toasty", "heated"},
		{"quiet", "silent", "hushed", "still", "muted"},
		{"loud", "noisy", "booming", "thunderous", "shrill"},
		{"old", "ancient", "aged", "worn", "weathered"},
		{"new", "fresh", "recent", "modern", "novel"},
		{"strong", "sturdy", "firm", "potent", "robust"},
		{"weak", "frail", "feeble", "faint", "fragile"},
		{"strange", "odd", "peculiar", "unusual", "curious"},
		{"calm", "serene", "placid", "composed", "tranquil"},
		{"angry", "furious", "irate", "vexed", "incensed"},
		{"afraid", "fearful", "uneasy", "apprehensive", "nervous"},
		{"certain", "sure", "convinced", "confident", "positive"},
		{"nearly", "almost", "practically", "virtually"},
		{"often", "frequently", "repeatedly", "regularly"},
		{"always", "invariably", "constantly", "perpetually"},
		{"never", "rarely", "seldom"},
		{"soon", "shortly", "presently", "briefly"},
		{"house", "dwelling", "residence", "home", "cottage"},
		{"room", "chamber", "hall", "space"},
		{"road", "street", "lane", "path", "avenue"},
		{"door", "gate", "portal", "entryway"},
		{"wind", "breeze", "gust", "draft", "gale"},
		{"light", "glow", "beam", "gleam", "lamplight"},
		{"shadow", "shade", "gloom", "silhouette"},
		{"voice", "tone", "murmur", "speech"},
		{"face", "visage", "countenance", "expression"},
		{"hand", "palm", "fist", "grip"},
	}
}

func buildContractionPairs() [][2]string {
	return [][2]string{
		{"do not", "don't"},
		{"does not", "doesn't"},
		{"did not", "didn't"},
		{"is not", "isn't"},
		{"are not", "aren't"},
		{"was not", "wasn't"},
		{"were not", "weren't"},
		{"have not", "haven't"},
		{"has not", "hasn't"},
		{"had not", "hadn't"},
		{"will not", "won't"},
		{"would not", "wouldn't"},
		{"could not", "couldn't"},
		{"should not", "shouldn't"},
		{"cannot", "can't"},
		{"it is", "it's"},
		{"that is", "that's"},
		{"there is", "there's"},
		{"they are", "they're"},
		{"we are", "we're"},
		{"you are", "you're"},
		{"i am", "I'm"},
		{"he is", "he's"},
		{"she is", "she's"},
		{"i have", "I've"},
		{"we have", "we've"},
		{"they have", "they've"},
		{"i would", "I'd"},
		{"he would", "he'd"},
		{"she would", "she'd"},
	}
}

func buildDiscourseMap() map[string][]string {
	return map[string][]string{
		"however":      {"nevertheless", "nonetheless", "still", "yet"},
		"nevertheless": {"however", "nonetheless", "still", "yet"},
		"therefore":    {"thus", "consequently", "hence"},
		"thus":         {"therefore", "consequently", "so"},
		"moreover":     {"furthermore", "besides", "additionally"},
		"furthermore":  {"moreover", "besides", "additionally"},
		"because":      {"since", "as"},
		"although":     {"though", "even though"},
		"though":       {"although", "even though"},
		"meanwhile":    {"at the same time", "in the meantime"},
		"suddenly":     {"abruptly", "all at once", "unexpectedly"},
		"finally":      {"at last", "eventually", "ultimately"},
		"perhaps":      {"maybe", "possibly"},
		"actually":     {"in fact", "truly"},
		"especially":   {"particularly", "notably"},
	}
}

func buildRedundantFillers() map[string]bool {
	return map[string]bool{
		"actually":    true,
		"basically":   true,
		"certainly":   true,
		"definitely":  true,
		"essentially": true,
		"literally":   true,
		"obviously":   true,
		"quite":       true,
		"really":      true,
		"simply":      true,
		"very":        true,
	}
}

func buildCognitiveVerbs() map[string]bool {
	return map[string]bool{
		"said":     true,
		"thought":  true,
		"knew":     true,
		"believed": true,
		"felt":     true,
		"noticed":  true,
		"realized": true,
		"saw":      true,
		"heard":    true,
		"hoped":    true,
		"feared":   true,
		"assumed":  true,
	}
}

func buildMobileAdverbs() map[string]bool {
	return map[string]bool{
		"slowly":      true,
		"quietly":     true,
		"softly":      true,
		"carefully":   true,
		"quickly":     true,
		"briefly":     true,
		"gently":      true,
		"silent":      false,
		"suddenly":    true,
		"gradually":   true,
		"eventually":  true,
		"finally":     true,
		"immediately": true,
		"tentatively": true,
	}
}

func buildSubordinators() map[string]bool {
	return map[string]bool{
		"because":  true,
		"although": true,
		"though":   true,
		"while":    true,
		"since":    true,
		"when":     true,
		"if":       true,
		"unless":   true,
		"before":   true,
		"after":    true,
		"until":    true,
	}
}

func buildSymmetricPairs() map[string]bool {
	return map[string]bool{
		"and": true,
		"or":  true,
	}
}

func (l *dewatermarkLexicon) pickSynonym(word string, rng *rand.Rand) (string, bool) {
	lower := strings.ToLower(word)
	if groupIDs, ok := l.synonymIndex[lower]; ok && len(groupIDs) > 0 {
		gid := groupIDs[rng.IntN(len(groupIDs))]
		group := l.synonymGroups[gid]
		return pickOtherFromSlice(group, lower, word, rng)
	}
	if alts, ok := l.discourseMap[lower]; ok && len(alts) > 0 {
		return pickOtherFromSlice(alts, lower, word, rng)
	}
	// Try simple regular inflection matching (-s, -ed, -ing) on base form.
	if repl, ok := l.pickInflectedSynonym(lower, word, rng); ok {
		return repl, true
	}
	return "", false
}

func (l *dewatermarkLexicon) pickInflectedSynonym(lower, orig string, rng *rand.Rand) (string, bool) {
	type suffixRule struct {
		suffix string
	}
	rules := []suffixRule{
		{suffix: "ing"},
		{suffix: "ed"},
		{suffix: "s"},
	}
	for _, r := range rules {
		if len(lower) <= len(r.suffix)+minClauseWordsForRestructure {
			continue
		}
		if !strings.HasSuffix(lower, r.suffix) {
			continue
		}
		stem := strings.TrimSuffix(lower, r.suffix)
		groupIDs, ok := l.synonymIndex[stem]
		if !ok || len(groupIDs) == 0 {
			continue
		}
		gid := groupIDs[rng.IntN(len(groupIDs))]
		cand, found := pickOtherFromSlice(l.synonymGroups[gid], stem, stem, rng)
		if !found || strings.Contains(cand, " ") {
			continue
		}
		inflected := applySimpleSuffix(cand, r.suffix)
		return matchWordCase(orig, inflected), true
	}
	return "", false
}

func applySimpleSuffix(base, suffix string) string {
	switch suffix {
	case "ing":
		if strings.HasSuffix(base, "e") && !strings.HasSuffix(base, "ee") {
			return strings.TrimSuffix(base, "e") + "ing"
		}
		return base + "ing"
	case "ed":
		if strings.HasSuffix(base, "e") {
			return base + "d"
		}
		return base + "ed"
	case "s":
		if strings.HasSuffix(base, "s") || strings.HasSuffix(base, "sh") ||
			strings.HasSuffix(base, "ch") || strings.HasSuffix(base, "x") {
			return base + "es"
		}
		return base + "s"
	default:
		return base
	}
}

func pickOtherFromSlice(items []string, current, orig string, rng *rand.Rand) (string, bool) {
	candidates := make([]string, 0, len(items))
	for _, item := range items {
		if item != current {
			candidates = append(candidates, item)
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	chosen := candidates[rng.IntN(len(candidates))]
	return matchWordCase(orig, chosen), true
}

func matchWordCase(orig, repl string) string {
	if orig == "" || repl == "" {
		return repl
	}
	if isAllUpperWord(orig) {
		return strings.ToUpper(repl)
	}
	runes := []rune(orig)
	if unicode.IsUpper(runes[0]) {
		repRunes := []rune(repl)
		repRunes[0] = unicode.ToUpper(repRunes[0])
		return string(repRunes)
	}
	return repl
}

func isAllUpperWord(s string) bool {
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsUpper(r) {
				return false
			}
		}
	}
	return hasLetter
}

func lowerFirstRune(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	// Preserve "I" and "I'm"/"I'd"/etc.
	if runes[0] == 'I' && (len(runes) == 1 || runes[1] == '\'' || runes[1] == '’' || runes[1] == ' ') {
		return s
	}
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func upperFirstRune(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
