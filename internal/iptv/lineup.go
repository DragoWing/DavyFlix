package iptv

import (
	"regexp"
	"sort"
	"strings"
)

// Channel is one live channel of a profile's lineup. URL is the provider's
// stream address and may embed the profile's credentials: it stays on the
// server, and clients only ever receive a proxy token for it.
type Channel struct {
	ID           string `json:"id"`
	Number       int    `json:"number,omitempty"`
	Name         string `json:"name"`
	LogoURL      string `json:"logo,omitempty"`
	CategoryID   string `json:"category_id"`
	EPGChannelID string `json:"epg_id,omitempty"`
	URL          string `json:"url"`
	// Ext is the container the provider serves at URL: m3u8 for HLS, ts for
	// MPEG-TS, or empty when unknown.
	Ext string `json:"ext,omitempty"`
	// TSURL is an MPEG-TS address for the same channel when the provider
	// offers one besides URL (Xtream panels serve both).
	TSURL string `json:"ts_url,omitempty"`
	// Library marks a DavyFlix Live channel built from the library, which the
	// API merges into the profile's lineup; Color is its accent. Neither is
	// ever part of a provider's own (cached) lineup.
	Library bool   `json:"-"`
	Color   string `json:"-"`
}

// Category is a channel group as the provider names it.
type Category struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Region string `json:"region,omitempty"`
	Count  int    `json:"count"`
}

// Lineup is a profile's live channels and their categories, in provider order.
type Lineup struct {
	Categories []Category `json:"categories"`
	Channels   []Channel  `json:"channels"`
}

// regionPrefix reads the country or region tag providers put in front of a
// group name: "NL | Sport", "DE: Kino", "[UK] News", "|NL| Film", "NL - Algemeen".
var regionPrefix = regexp.MustCompile(`^[\s|\[(]*([A-Za-z]{2,3})\s*[|:\])\-–]+`)

// regionOf returns the upper-case region tag of a group name, or "".
func regionOf(name string) string {
	m := regionPrefix.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	tag := strings.ToUpper(m[1])
	// A short first word is not always a region ("TV 1", "HD Sport").
	switch tag {
	case "TV", "HD", "FHD", "UHD", "SD", "VIP", "PPV", "THE", "ALL", "NEW", "24", "4K":
		return ""
	}
	return tag
}

// vodGroup matches group names of on-demand content some M3U exports mix into
// their live playlist.
var vodGroup = regexp.MustCompile(`(?i)\b(vod|movies?|films?|series|serie|séries|tv ?shows?|boxsets?|24/7 ?movies)\b`)

// vodPath matches stream URLs that address on-demand content.
var vodPath = regexp.MustCompile(`(?i)/(movie|movies|series|vod)/|\.(mp4|mkv|avi|mov|wmv|m4v|webm)(\?|$)`)

// isVOD reports whether a playlist entry is a movie or series episode rather
// than a live channel.
func isVOD(group, streamURL string) bool {
	if vodPath.MatchString(streamURL) {
		return true
	}
	return vodGroup.MatchString(group)
}

// finish fills category counts and regions, drops empty categories, and
// numbers the channels when the provider did not.
func (l *Lineup) finish() {
	counts := make(map[string]int, len(l.Categories))
	for _, ch := range l.Channels {
		counts[ch.CategoryID]++
	}
	kept := l.Categories[:0]
	for _, c := range l.Categories {
		c.Count = counts[c.ID]
		if c.Count == 0 {
			continue
		}
		c.Region = regionOf(c.Name)
		kept = append(kept, c)
	}
	l.Categories = kept
	// Playlists without channel numbers get the TV-box numbering: their
	// position, from 1, so number keys and the guide work the same.
	numbered := false
	for _, ch := range l.Channels {
		if ch.Number > 0 {
			numbered = true
			break
		}
	}
	if !numbered {
		for i := range l.Channels {
			l.Channels[i].Number = i + 1
		}
	}
	if l.Channels == nil {
		l.Channels = []Channel{}
	}
	if l.Categories == nil {
		l.Categories = []Category{}
	}
}

// Find returns the channel with id.
func (l *Lineup) Find(id string) (Channel, bool) {
	for _, ch := range l.Channels {
		if ch.ID == id {
			return ch, true
		}
	}
	return Channel{}, false
}

// Regions lists the distinct region tags of the lineup's categories, most
// channels first.
func (l *Lineup) Regions() []string {
	totals := map[string]int{}
	for _, c := range l.Categories {
		if c.Region != "" {
			totals[c.Region] += c.Count
		}
	}
	out := make([]string, 0, len(totals))
	for r := range totals {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if totals[out[i]] != totals[out[j]] {
			return totals[out[i]] > totals[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}
