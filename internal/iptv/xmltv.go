package iptv

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"io"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Programme is one guide entry.
type Programme struct {
	Title       string    `json:"t"`
	Subtitle    string    `json:"s,omitempty"`
	Description string    `json:"d,omitempty"`
	Category    string    `json:"c,omitempty"`
	Start       time.Time `json:"a"`
	Stop        time.Time `json:"b"`
	// ContentID and ImageURL are set only on DavyFlix Live programmes, which
	// name the movie or episode that is on.
	ContentID string `json:"-"`
	ImageURL  string `json:"-"`
}

// Guide maps a lineup channel id to its programmes in start order.
type Guide map[string][]Programme

// Guide limits: a provider's full XMLTV export can be hundreds of MiB and
// cover two weeks; DavyFlix keeps a window around now and a per-channel cap.
const (
	maxGuideBytes           = 768 << 20
	maxProgrammesPerChannel = 200
)

// guideWindow is the span of programmes kept: what just aired through the
// next day and a half.
func guideWindow(now time.Time) (time.Time, time.Time) {
	return now.Add(-3 * time.Hour), now.Add(36 * time.Hour)
}

// matcher maps XMLTV channel ids and display names to lineup channel ids.
type matcher struct {
	byID   map[string][]string
	byName map[string][]string
}

func newMatcher(l *Lineup) matcher {
	m := matcher{byID: map[string][]string{}, byName: map[string][]string{}}
	for _, ch := range l.Channels {
		if ch.EPGChannelID != "" {
			key := strings.ToLower(ch.EPGChannelID)
			m.byID[key] = append(m.byID[key], ch.ID)
		}
		if n := normalizeName(ch.Name); n != "" {
			m.byName[n] = append(m.byName[n], ch.ID)
		}
	}
	return m
}

// normalizeName folds a channel name for matching guide display names:
// lower-case letters and digits only, with quality and region tags removed.
func normalizeName(name string) string {
	name = strings.ToLower(name)
	if r := regionPrefix.FindStringSubmatchIndex(name); r != nil && regionOf(name) != "" {
		name = name[r[1]:]
	}
	var b strings.Builder
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch word {
		case "hd", "fhd", "uhd", "sd", "4k", "hevc", "h265", "backup", "raw":
			continue
		}
		b.WriteString(word)
	}
	return b.String()
}

type xmltvChannel struct {
	ID    string   `xml:"id,attr"`
	Names []string `xml:"display-name"`
}

type xmltvText struct {
	Lang  string `xml:"lang,attr"`
	Value string `xml:",chardata"`
}

type xmltvProgramme struct {
	Start      string      `xml:"start,attr"`
	Stop       string      `xml:"stop,attr"`
	Channel    string      `xml:"channel,attr"`
	Titles     []xmltvText `xml:"title"`
	Subtitles  []xmltvText `xml:"sub-title"`
	Descs      []xmltvText `xml:"desc"`
	Categories []xmltvText `xml:"category"`
}

// parseXMLTV streams an XMLTV document (plain or gzip) and returns the
// programmes of the lineup's channels inside the guide window around now.
func parseXMLTV(r io.Reader, lineup *Lineup, now time.Time, preferLang string) (Guide, error) {
	br := bufio.NewReaderSize(io.LimitReader(r, maxGuideBytes), 64<<10)
	if magic, err := br.Peek(2); err == nil && bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer func() { _ = gz.Close() }()
		br = bufio.NewReaderSize(io.LimitReader(gz, maxGuideBytes), 64<<10)
	}
	from, to := guideWindow(now)
	match := newMatcher(lineup)
	// targets maps an XMLTV channel id to the lineup channels it feeds.
	targets := map[string][]string{}
	resolve := func(xmltvID string) []string {
		key := strings.ToLower(xmltvID)
		if t, ok := targets[key]; ok {
			return t
		}
		t := match.byID[key]
		targets[key] = t
		return t
	}
	guide := Guide{}
	dec := xml.NewDecoder(br)
	dec.Strict = false
	dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// A truncated or slightly malformed export still yields what was
			// read before the fault.
			if len(guide) > 0 {
				break
			}
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "channel":
			var c xmltvChannel
			if err := dec.DecodeElement(&c, &start); err != nil {
				continue
			}
			key := strings.ToLower(c.ID)
			ids := append([]string(nil), match.byID[key]...)
			for _, name := range c.Names {
				ids = append(ids, match.byName[normalizeName(name)]...)
			}
			targets[key] = dedupe(ids)
		case "programme":
			channels := resolve(attr(start, "channel"))
			if len(channels) == 0 {
				_ = dec.Skip()
				continue
			}
			begin, ok1 := parseXMLTVTime(attr(start, "start"))
			end, ok2 := parseXMLTVTime(attr(start, "stop"))
			if !ok1 || !ok2 || !end.After(begin) || end.Before(from) || begin.After(to) {
				_ = dec.Skip()
				continue
			}
			var p xmltvProgramme
			if err := dec.DecodeElement(&p, &start); err != nil {
				continue
			}
			prog := Programme{
				Title:       pickText(p.Titles, preferLang),
				Subtitle:    pickText(p.Subtitles, preferLang),
				Description: truncate(pickText(p.Descs, preferLang), 600),
				Category:    pickText(p.Categories, preferLang),
				Start:       begin.UTC(),
				Stop:        end.UTC(),
			}
			if prog.Title == "" {
				continue
			}
			for _, id := range channels {
				if len(guide[id]) < maxProgrammesPerChannel {
					guide[id] = append(guide[id], prog)
				}
			}
		}
	}
	for id, progs := range guide {
		sort.SliceStable(progs, func(i, j int) bool { return progs[i].Start.Before(progs[j].Start) })
		guide[id] = dedupeProgrammes(progs)
	}
	return guide, nil
}

func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// parseXMLTVTime reads "20060102150405 -0700"; the offset is optional (UTC)
// and some exporters drop the seconds.
func parseXMLTVTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"20060102150405 -0700", "20060102150405 MST", "20060102150405", "200601021504 -0700", "200601021504"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	// "20060102150405-0700" without the space.
	if len(s) == 19 {
		if t, err := time.Parse("20060102150405-0700", s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func pickText(texts []xmltvText, lang string) string {
	if len(texts) == 0 {
		return ""
	}
	if lang != "" {
		for _, t := range texts {
			if strings.EqualFold(t.Lang, lang) || strings.HasPrefix(strings.ToLower(t.Lang), strings.ToLower(lang)+"-") {
				return strings.TrimSpace(t.Value)
			}
		}
	}
	return strings.TrimSpace(texts[0].Value)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

func dedupe(ids []string) []string {
	if len(ids) < 2 {
		return ids
	}
	seen := make(map[string]bool, len(ids))
	out := ids[:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// dedupeProgrammes drops entries that repeat the previous one's start, which
// happens when two guide channels feed one lineup channel.
func dedupeProgrammes(progs []Programme) []Programme {
	out := progs[:0]
	for i, p := range progs {
		if i > 0 && p.Start.Equal(out[len(out)-1].Start) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// NowNext returns the programme airing at t and the one after it.
func NowNext(progs []Programme, t time.Time) (now, next *Programme) {
	for i := range progs {
		p := &progs[i]
		if !p.Stop.After(t) {
			continue
		}
		if !p.Start.After(t) {
			now = p
			if i+1 < len(progs) {
				next = &progs[i+1]
			}
			return now, next
		}
		return nil, p
	}
	return nil, nil
}

// Window returns the programmes overlapping [from, to).
func Window(progs []Programme, from, to time.Time) []Programme {
	out := make([]Programme, 0, 8)
	for _, p := range progs {
		if p.Stop.After(from) && p.Start.Before(to) {
			out = append(out, p)
		}
	}
	return out
}
