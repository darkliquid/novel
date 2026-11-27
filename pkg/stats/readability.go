package stats

import (
	"math"
	"strings"
	"unicode"
)

const (
	wordsPerMinuteRead  = 250.0
	wordsPerMinuteSpeak = 150.0
	complexSyllables    = 3
	shortWordMaxLen     = 3
	round2Factor        = 100
	perHundredScale     = 100.0

	freBase        = 206.835
	freWordPerSent = 1.015
	freSylPerWord  = 84.6

	fkWordPerSent = 0.39
	fkSylPerWord  = 11.8
	fkOffset      = 15.59

	fogScale = 0.4

	smogScale  = 1.0430
	smogNorm   = 30.0
	smogOffset = 3.1291

	clCharWeight = 0.0588
	clSentWeight = 0.296
	clOffset     = 15.8

	ariCharWeight = 4.71
	ariWordWeight = 0.5
	ariOffset     = 21.43
)

// ReadabilityReport summarizes standard readability indices for prose.
type ReadabilityReport struct {
	Words               int     `json:"words"`
	Sentences           int     `json:"sentences"`
	Syllables           int     `json:"syllables"`
	Characters          int     `json:"characters"`
	ComplexWords        int     `json:"complexWords"`
	AvgSyllablesPerWord float64 `json:"avgSyllablesPerWord"`
	FleschReadingEase   float64 `json:"fleschReadingEase"`
	FleschKincaidGrade  float64 `json:"fleschKincaidGrade"`
	GunningFog          float64 `json:"gunningFog"`
	SMOGIndex           float64 `json:"smogIndex"`
	ColemanLiau         float64 `json:"colemanLiau"`
	ARI                 float64 `json:"ari"`
	ReadingTimeMinutes  float64 `json:"readingTimeMinutes"`
	SpeakingTimeMinutes float64 `json:"speakingTimeMinutes"`
}

// CountSyllables estimates English syllable counts for a word using vowel-group
// heuristics and common silent-e / suffix adjustments.
func CountSyllables(word string) int {
	var clean strings.Builder
	for _, r := range strings.ToLower(word) {
		if r >= 'a' && r <= 'z' {
			clean.WriteRune(r)
		}
	}
	w := clean.String()
	if len(w) == 0 {
		return 0
	}
	if len(w) <= shortWordMaxLen {
		return 1
	}

	// Strip silent trailing 'e' unless "-le" after consonant.
	if strings.HasSuffix(w, "e") && !strings.HasSuffix(w, "le") {
		w = strings.TrimSuffix(w, "e")
	} else if strings.HasSuffix(w, "es") || strings.HasSuffix(w, "ed") {
		if len(w) > 4 && !strings.HasSuffix(w, "ted") && !strings.HasSuffix(w, "ded") &&
			!strings.HasSuffix(w, "ses") && !strings.HasSuffix(w, "zes") {
			w = w[:len(w)-2]
		}
	}

	vowels := "aeiouy"
	count := 0
	prevVowel := false
	for _, r := range w {
		isV := strings.ContainsRune(vowels, r)
		if isV && !prevVowel {
			count++
		}
		prevVowel = isV
	}
	if count == 0 {
		return 1
	}
	return count
}

// ComputeReadability calculates readability formulas from plain prose text.
func ComputeReadability(plain string) ReadabilityReport {
	words := extractWords(plain)
	sentences := splitSentences(plain)
	wc := len(words)
	sc := len(sentences)
	if sc == 0 && wc > 0 {
		sc = 1
	}

	syllables := 0
	complexW := 0
	chars := 0
	for _, w := range words {
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				chars++
			}
		}
		sy := CountSyllables(w)
		syllables += sy
		if sy >= complexSyllables {
			complexW++
		}
	}

	if wc == 0 || sc == 0 {
		return ReadabilityReport{}
	}

	wPerS := float64(wc) / float64(sc)
	sPerW := float64(syllables) / float64(wc)
	cPer100W := (float64(chars) / float64(wc)) * perHundredScale
	sPer100W := (float64(sc) / float64(wc)) * perHundredScale

	fre := freBase - freWordPerSent*wPerS - freSylPerWord*sPerW
	fk := fkWordPerSent*wPerS + fkSylPerWord*sPerW - fkOffset
	fog := fogScale * (wPerS + perHundredScale*(float64(complexW)/float64(wc)))
	smog := smogScale*math.Sqrt(float64(complexW)*(smogNorm/float64(sc))) + smogOffset
	cl := clCharWeight*cPer100W - clSentWeight*sPer100W - clOffset
	ari := ariCharWeight*(float64(chars)/float64(wc)) + ariWordWeight*wPerS - ariOffset

	return ReadabilityReport{
		Words:               wc,
		Sentences:           sc,
		Syllables:           syllables,
		Characters:          chars,
		ComplexWords:        complexW,
		AvgSyllablesPerWord: round2(sPerW),
		FleschReadingEase:   round2(fre),
		FleschKincaidGrade:  round2(fk),
		GunningFog:          round2(fog),
		SMOGIndex:           round2(smog),
		ColemanLiau:         round2(cl),
		ARI:                 round2(ari),
		ReadingTimeMinutes:  round2(float64(wc) / wordsPerMinuteRead),
		SpeakingTimeMinutes: round2(float64(wc) / wordsPerMinuteSpeak),
	}
}

func round2(v float64) float64 {
	return math.Round(v*round2Factor) / round2Factor
}
