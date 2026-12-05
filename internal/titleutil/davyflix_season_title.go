package titleutil

import (
	"strconv"
	"strings"
)

// DavyFlix: numbered season stand-ins.
//
// numberedSeasonWords are the words providers write before the season number
// when a season has no name of its own: TMDB's "Season 3" in English,
// "Seizoen 3" in Dutch, "Staffel 3" in German, TVDB's "Season 3", and Silo's
// own fallback "Season 3".
var numberedSeasonWords = map[string]bool{
	"season": true, "seizoen": true, "staffel": true, "saison": true, "temporada": true,
	"stagione": true, "säsong": true, "sæson": true, "sesong": true, "sezon": true,
	"sezonul": true, "kausi": true, "series": true, "seria": true, "série": true,
	"serie": true, "сезон": true, "σεζόν": true, "עונה": true, "الموسم": true,
	"sezóna": true, "évad": true, "sezona": true, "fasi": true, "musim": true, "mùa": true,
	"시즌": true, "シーズン": true, "ฤดูกาลที่": true,
}

// numberedSeasonSuffixes are the words written after "<number>." in the
// languages that put the number first ("3. Sezon", "3. évad").
var numberedSeasonSuffixes = map[string]bool{"sezon": true, "évad": true, "sezóna": true, "sezona": true, "staffel": true}

// IsNumberedSeasonTitle reports whether title is only a numbered stand-in for
// season number, such as "Season 3", "Seizoen 3", "3. Sezon", "第 3 季" or
// "Specials" for season 0, rather than a real season name like
// "Murder House" or "Season 1: Murder House".
func IsNumberedSeasonTitle(title string, number int) bool {
	title = strings.ToLower(strings.TrimSpace(strings.Map(dropBidiMark, title)))
	if title == "" {
		return false
	}
	if number == 0 {
		switch title {
		case "specials", "special", "speciale afleveringen", "extra's", "extras", "season 0", "seizoen 0":
			return true
		}
	}
	n := strconv.Itoa(number)
	switch title {
	case "第 " + n + " 季", "第" + n + "季", "シーズン" + n, "시즌" + n, "s" + n, "s0" + n:
		return true
	}
	fields := strings.Fields(title)
	if len(fields) != 2 {
		return false
	}
	if numberedSeasonWords[fields[0]] && sameNumber(fields[1], number) {
		return true
	}
	return numberedSeasonSuffixes[fields[1]] && strings.HasSuffix(fields[0], ".") && sameNumber(strings.TrimSuffix(fields[0], "."), number)
}
