package stream

// DavyFlix: rank provider streams by the profile's preferred audio language.
//
// A profile that prefers German audio should get the German dub, the German
// "DL" (dual language) release or a MULTI release that names German before a
// release in the original language only. The rank reads the structured
// languages a provider declares (AIOStreams streamData.parsedFile.languages,
// the parsed AudioLanguages, probed or declared audio tracks) and the stream
// name/description/release name, where languages appear as names
// (German/Deutsch), codes (GER/DEU/DE) or flags. A language that only appears
// next to a subtitle word ("NL subs", "Subs: Dutch") is subtitle evidence and
// never counts as audio.

import (
	"strings"
	"unicode"

	"github.com/Silo-Server/silo-server/internal/lang"
)

// AudioLanguageRank orders candidates for one preferred audio language. Lower
// is better.
type AudioLanguageRank int

const (
	// AudioLanguageMatch: the candidate carries the preferred language.
	AudioLanguageMatch AudioLanguageRank = iota
	// AudioLanguageMultiUnnamed: a MULTI/dual-audio release that does not name
	// its languages, or names them without the preferred one being ruled out.
	AudioLanguageMultiUnnamed
	// AudioLanguageUnknown: no language signal at all.
	AudioLanguageUnknown
	// AudioLanguageOther: only other languages are named.
	AudioLanguageOther
)

// AudioLanguageEvidence is what one candidate tells about its audio.
type AudioLanguageEvidence struct {
	// Structured languages: provider-declared or parsed audio languages and
	// the languages of declared/probed audio tracks.
	Languages []string
	// Probed marks Languages as measured from the file itself (a probe), so a
	// structured language is trusted even when the text names it only as a
	// subtitle.
	Probed bool
	// MultiAudio is the provider's MULTI/dual-audio flag.
	MultiAudio bool
	// Texts are the stream's name, description, release name and file name.
	Texts []string
}

// DavyFlixStreamData is the optional AIOStreams `streamData` block (sent when
// the instance runs with PROVIDE_STREAM_DATA=true). Only the parsed languages
// are read.
type DavyFlixStreamData struct {
	ParsedFile *struct {
		Languages []string `json:"languages"`
	} `json:"parsedFile"`
	Languages []string `json:"languages"`
}

// mergeStreamDataLanguages adds the languages AIOStreams parsed itself to
// AudioLanguages, and its "Multi"/"Dual Audio" labels to the multi-audio flag.
func mergeStreamDataLanguages(s *StreamCandidate) {
	if s == nil || s.StreamData == nil {
		return
	}
	declared := append([]string(nil), s.StreamData.Languages...)
	if s.StreamData.ParsedFile != nil {
		declared = append(declared, s.StreamData.ParsedFile.Languages...)
	}
	seen := map[string]bool{}
	for _, existing := range s.AudioLanguages {
		seen[AudioLanguageBase(existing)] = true
	}
	for _, value := range declared {
		lower := strings.ToLower(strings.TrimSpace(value))
		if strings.HasPrefix(lower, "multi") || strings.HasPrefix(lower, "dual") {
			s.IsMultiAudio = true
			continue
		}
		base := AudioLanguageBase(value)
		if base == "" || seen[base] {
			continue
		}
		seen[base] = true
		if code := canonicalAudioLanguage(value); code != "" {
			s.AudioLanguages = append(s.AudioLanguages, code)
		} else {
			s.AudioLanguages = append(s.AudioLanguages, base)
		}
	}
}

// AudioLanguageBase folds a language tag, ISO 639 code or English/native name
// onto its ISO 639-1 base ("de" for German, ger, deu, de-AT, Deutsch). Returns
// "" for unknown input and for "und"/"mul".
func AudioLanguageBase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	if base, ok := audioLanguageWords[lower]; ok {
		return base
	}
	if base := CanonicalLanguageBase(value); knownAudioLanguageBase(base) {
		return base
	}
	if base := strings.ToLower(lang.PrimaryLanguage(strings.ReplaceAll(value, "_", "-"))); knownAudioLanguageBase(base) && len(base) <= 3 {
		return base
	}
	return ""
}

const (
	languageUndetermined = "und"
	languageMultiple     = "mul"
)

// knownAudioLanguageBase rejects empty, undetermined and "multiple" codes.
func knownAudioLanguageBase(base string) bool {
	switch base {
	case "", languageUndetermined, languageMultiple:
		return false
	}
	return true
}

// PreferredAudioLanguageRank ranks one candidate for the preferred audio
// language. original is the title's original language: a candidate without
// any language signal plays the original audio, so when the preference is the
// original language it counts as a match. An empty or unknown preference
// ranks everything AudioLanguageMatch (no reordering).
func PreferredAudioLanguageRank(evidence AudioLanguageEvidence, preferred, original string) AudioLanguageRank {
	want := AudioLanguageBase(preferred)
	if want == "" {
		return AudioLanguageMatch
	}
	text := scanAudioLanguageText(evidence.Texts, want)

	matched := text.audio[want]
	otherNamed := false
	for base := range text.audio {
		if base != want {
			otherNamed = true
		}
	}
	for _, value := range evidence.Languages {
		base := AudioLanguageBase(value)
		if base == "" {
			continue
		}
		if base == want {
			// A parsed language the text names only as a subtitle is the
			// parser reading a subtitle tag, not an audio track.
			if evidence.Probed || !text.subtitle[want] || text.audio[want] {
				matched = true
			}
			continue
		}
		if evidence.Probed || !text.subtitle[base] || text.audio[base] {
			otherNamed = true
		}
	}
	if matched {
		return AudioLanguageMatch
	}
	if evidence.MultiAudio || text.multi {
		return AudioLanguageMultiUnnamed
	}
	if otherNamed {
		return AudioLanguageOther
	}
	if originalBase := AudioLanguageBase(original); originalBase != "" && originalBase == want {
		return AudioLanguageMatch
	}
	return AudioLanguageUnknown
}

type audioLanguageTextScan struct {
	audio    map[string]bool
	subtitle map[string]bool
	multi    bool
}

// scanAudioLanguageText reads language mentions from release text. want is the
// preferred base language; it enables the German-only "DL" convention.
func scanAudioLanguageText(texts []string, want string) audioLanguageTextScan {
	scan := audioLanguageTextScan{audio: map[string]bool{}, subtitle: map[string]bool{}}
	for _, text := range texts {
		for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' || r == '|' }) {
			scanAudioLanguageLine(line, want, &scan)
		}
	}
	return scan
}

type audioLanguageToken struct {
	text  string
	lower string
	flag  string
}

func scanAudioLanguageLine(line, want string, scan *audioLanguageTextScan) {
	tokens := tokenizeAudioLanguageLine(line)
	// A line that starts with a subtitle word or icon lists subtitles.
	subtitleLine := false
	if len(tokens) > 0 {
		first := tokens[0]
		subtitleLine = isSubtitleWord(first.lower) || first.text == "💬" || first.text == "📝"
	}
	for i, token := range tokens {
		base := ""
		switch {
		case token.flag != "":
			base = audioLanguageFlags[token.flag]
		case token.lower == "dl" && token.text == "DL" && previousWord(tokens, i) != "web":
			// German scene convention: "German.DL" / "DL" = German + original.
			// WEB-DL is a source, not a language.
			scan.multi = true
			if want == "de" {
				base = "de"
			}
		case token.lower == "multi" || token.lower == "multilingual" || token.lower == "multiaudio" ||
			(token.lower == "dual" && nextWord(tokens, i) == "audio") || token.lower == "dualaudio":
			if !subtitleLine && !isSubtitleWord(nextWord(tokens, i)) {
				scan.multi = true
			}
			continue
		default:
			base = audioLanguageTokenBase(token)
		}
		if base == "" {
			continue
		}
		if subtitleLine || isSubtitleWord(nextWord(tokens, i)) || isSubtitleWord(previousWord(tokens, i)) {
			scan.subtitle[base] = true
			continue
		}
		scan.audio[base] = true
	}
}

// tokenizeAudioLanguageLine splits on anything that is not a letter or digit,
// keeping each flag emoji (a regional-indicator pair) and the subtitle icons as
// their own tokens.
func tokenizeAudioLanguageLine(line string) []audioLanguageToken {
	var tokens []audioLanguageToken
	runes := []rune(line)
	var word []rune
	flush := func() {
		if len(word) > 0 {
			text := string(word)
			tokens = append(tokens, audioLanguageToken{text: text, lower: strings.ToLower(text)})
			word = word[:0]
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case isRegionalIndicator(r) && i+1 < len(runes) && isRegionalIndicator(runes[i+1]):
			flush()
			code := string([]rune{'a' + (r - 0x1F1E6), 'a' + (runes[i+1] - 0x1F1E6)})
			tokens = append(tokens, audioLanguageToken{text: string(runes[i : i+2]), flag: code})
			i++
		case r == '💬' || r == '📝':
			flush()
			tokens = append(tokens, audioLanguageToken{text: string(r)})
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			word = append(word, r)
		default:
			flush()
		}
	}
	flush()
	return tokens
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

func nextWord(tokens []audioLanguageToken, i int) string {
	if i+1 < len(tokens) {
		return tokens[i+1].lower
	}
	return ""
}

func previousWord(tokens []audioLanguageToken, i int) string {
	if i > 0 {
		return tokens[i-1].lower
	}
	return ""
}

func isSubtitleWord(word string) bool {
	switch word {
	case "sub", "subs", "subbed", "subtitle", "subtitles", "subtitled", "st", "ondertitel", "ondertitels",
		"ondertiteld", "untertitel", "untertitelt", "sous", "soustitres", "vostfr", "sottotitoli", "subtitulos",
		"subtitulado", "legendas", "legendado", "nlsub", "nlsubs", "engsub", "engsubs", "multisub", "multisubs":
		return true
	}
	return false
}

// audioLanguageTokenBase maps one release-text word to a base language.
// Language names (English and native) and ISO 639-2 codes match in any case;
// two-letter codes only in upper case, so the words "de" or "en" in a title do
// not read as languages. IT, HI (hearing impaired) and NO are left out: they
// are titles and tags more often than languages.
func audioLanguageTokenBase(token audioLanguageToken) string {
	if base, ok := audioLanguageWords[token.lower]; ok {
		return base
	}
	if base, ok := audioLanguageCodes3[token.lower]; ok {
		return base
	}
	if len(token.text) == 2 && token.text == strings.ToUpper(token.text) {
		if base, ok := audioLanguageCodes2[token.lower]; ok {
			return base
		}
	}
	return ""
}

// audioLanguageWords: English and native language names, plus dub words that
// name their language ("GerDub", "NLDub").
var audioLanguageWords = map[string]string{
	"english": "en", "englisch": "en", "engels": "en", "anglais": "en",
	"german": "de", "deutsch": "de", "duits": "de", "allemand": "de", "tedesco": "de", "aleman": "de", "alemán": "de", "gerdub": "de", "germandub": "de",
	"dutch": "nl", "nederlands": "nl", "flemish": "nl", "vlaams": "nl", "niederlandisch": "nl", "niederländisch": "nl", "nldub": "nl", "dutchdub": "nl",
	"french": "fr", "francais": "fr", "français": "fr", "frans": "fr", "truefrench": "fr", "vff": "fr", "vfq": "fr", "vf": "fr", "vf2": "fr",
	"spanish": "es", "espanol": "es", "español": "es", "castellano": "es", "latino": "es", "spaans": "es",
	"italian": "it", "italiano": "it", "italiaans": "it",
	"portuguese": "pt", "português": "pt", "brazilian": "pt",
	"polish": "pl", "polski": "pl", "russian": "ru", "russisch": "ru", "ukrainian": "uk",
	"japanese": "ja", "korean": "ko", "chinese": "zh", "mandarin": "zh", "cantonese": "zh",
	"hindi": "hi", "tamil": "ta", "telugu": "te", "arabic": "ar", "turkish": "tr", "turkce": "tr", "türkçe": "tr",
	"swedish": "sv", "svenska": "sv", "norwegian": "no", "norsk": "no", "danish": "da", "dansk": "da",
	"finnish": "fi", "suomi": "fi", "czech": "cs", "hungarian": "hu", "magyar": "hu", "greek": "el",
	"romanian": "ro", "hebrew": "he", "thai": "th", "vietnamese": "vi", "indonesian": "id",
}

// audioLanguageCodes3: ISO 639-2 codes (terminology and bibliographic).
var audioLanguageCodes3 = map[string]string{
	"eng": "en", "ger": "de", "deu": "de", "nld": "nl", "dut": "nl", "fre": "fr", "fra": "fr",
	"spa": "es", "esp": "es", "ita": "it", "por": "pt", "pol": "pl", "rus": "ru", "ukr": "uk",
	"jpn": "ja", "kor": "ko", "chi": "zh", "zho": "zh", "hin": "hi", "tam": "ta", "tel": "te",
	"ara": "ar", "tur": "tr", "swe": "sv", "nor": "no", "dan": "da", "fin": "fi", "cze": "cs",
	"ces": "cs", "hun": "hu", "gre": "el", "ell": "el", "rum": "ro", "ron": "ro", "heb": "he",
	"tha": "th", "vie": "vi", "ind": "id",
}

// audioLanguageCodes2: upper-case two-letter codes as release text uses them.
var audioLanguageCodes2 = map[string]string{
	"en": "en", "de": "de", "nl": "nl", "fr": "fr", "es": "es", "pt": "pt", "pl": "pl",
	"ru": "ru", "ja": "ja", "jp": "ja", "ko": "ko", "kr": "ko", "zh": "zh", "cn": "zh",
	"tr": "tr", "sv": "sv", "se": "sv", "da": "da", "dk": "da", "fi": "fi", "cs": "cs",
	"hu": "hu", "el": "el", "ro": "ro", "he": "he", "th": "th", "vi": "vi",
}

// audioLanguageFlags maps flag emoji (as their two-letter region code) to the
// language AIOStreams-style formatters mean by them.
var audioLanguageFlags = map[string]string{
	"gb": "en", "us": "en", "de": "de", "at": "de", "nl": "nl", "fr": "fr", "es": "es", "mx": "es",
	"it": "it", "pt": "pt", "br": "pt", "pl": "pl", "ru": "ru", "ua": "uk", "jp": "ja", "kr": "ko",
	"cn": "zh", "tw": "zh", "in": "hi", "tr": "tr", "se": "sv", "no": "no", "dk": "da", "fi": "fi",
	"cz": "cs", "hu": "hu", "gr": "el", "ro": "ro", "il": "he", "th": "th", "vn": "vi",
}
