package iptv

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// maxM3ULine bounds one playlist line; real lines are well under 4 KiB.
const maxM3ULine = 64 << 10

// m3uResult is a parsed playlist: its live lineup and the guide URL its
// header advertises (url-tvg / x-tvg-url), if any.
type m3uResult struct {
	Lineup   Lineup
	GuideURL string
}

// parseM3U reads an extended M3U playlist and keeps the live channels. On-
// demand entries (movies, series) are dropped; see isVOD.
func parseM3U(r io.Reader) (m3uResult, error) {
	var (
		res        m3uResult
		scanner    = bufio.NewScanner(r)
		pending    *Channel
		group      string
		categories = map[string]bool{}
		seen       = map[string]bool{}
	)
	scanner.Buffer(make([]byte, 0, 64<<10), maxM3ULine)
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "#EXTM3U"):
			attrs := parseAttrs(line[len("#EXTM3U"):])
			for _, key := range []string{"url-tvg", "x-tvg-url"} {
				if v := attrs[key]; v != "" && res.GuideURL == "" {
					// Several guides may be listed comma-separated; use the first.
					res.GuideURL = strings.TrimSpace(strings.SplitN(v, ",", 2)[0])
				}
			}
		case strings.HasPrefix(line, "#EXTINF:"):
			body := line[len("#EXTINF:"):]
			attrPart, name := body, ""
			if i := firstUnquotedComma(body); i >= 0 {
				attrPart, name = body[:i], strings.TrimSpace(body[i+1:])
			}
			attrs := parseAttrs(attrPart)
			if name == "" {
				name = attrs["tvg-name"]
			}
			ch := &Channel{
				Name:         name,
				LogoURL:      attrs["tvg-logo"],
				EPGChannelID: attrs["tvg-id"],
			}
			if n, err := strconv.Atoi(attrs["tvg-chno"]); err == nil && n > 0 {
				ch.Number = n
			}
			group = attrs["group-title"]
			pending = ch
		case strings.HasPrefix(line, "#EXTGRP:"):
			if group == "" {
				group = strings.TrimSpace(line[len("#EXTGRP:"):])
			}
		case strings.HasPrefix(line, "#"):
			continue
		default:
			if pending == nil {
				continue
			}
			ch := pending
			pending = nil
			ch.URL = line
			g := strings.TrimSpace(group)
			group = ""
			if isVOD(g, ch.URL) || seen[ch.URL] {
				continue
			}
			seen[ch.URL] = true
			if g == "" {
				g = "Overig"
			}
			ch.CategoryID = categoryID(g)
			if !categories[ch.CategoryID] {
				categories[ch.CategoryID] = true
				res.Lineup.Categories = append(res.Lineup.Categories, Category{ID: ch.CategoryID, Name: g})
			}
			ch.ID = channelID(ch.URL)
			ch.Ext = extOf(ch.URL)
			if ch.Name == "" {
				ch.Name = ch.EPGChannelID
			}
			res.Lineup.Channels = append(res.Lineup.Channels, *ch)
		}
	}
	if err := scanner.Err(); err != nil {
		return m3uResult{}, err
	}
	res.Lineup.finish()
	return res, nil
}

// parseAttrs reads key="value" pairs (quotes optional) from an EXTINF or
// EXTM3U line. Keys are lower-cased.
func parseAttrs(s string) map[string]string {
	out := map[string]string{}
	for {
		eq := strings.IndexByte(s, '=')
		if eq < 0 {
			return out
		}
		key := strings.ToLower(strings.TrimSpace(s[:eq]))
		if sp := strings.LastIndexAny(key, " \t"); sp >= 0 {
			key = key[sp+1:]
		}
		rest := s[eq+1:]
		var value string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				value, s = rest[1:], ""
			} else {
				value, s = rest[1:1+end], rest[end+2:]
			}
		} else {
			end := strings.IndexAny(rest, " \t")
			if end < 0 {
				value, s = rest, ""
			} else {
				value, s = rest[:end], rest[end:]
			}
		}
		if key != "" {
			out[key] = strings.TrimSpace(value)
		}
	}
}

// firstUnquotedComma finds the comma that separates EXTINF attributes from
// the display name; commas inside quoted attribute values do not count, and
// the name itself may contain commas.
func firstUnquotedComma(s string) int {
	inQuote := false
	for i, r := range s {
		switch r {
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				return i
			}
		}
	}
	return -1
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func categoryID(name string) string { return "g" + shortHash(strings.ToLower(name)) }

func channelID(streamURL string) string { return "c" + shortHash(streamURL) }

// extOf returns the lower-case container extension of a stream URL path:
// m3u8, ts, or "" for anything else.
func extOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), ".")) {
	case "m3u8", "m3u":
		return "m3u8"
	case "ts", "mpegts":
		return "ts"
	}
	if strings.Contains(strings.ToLower(u.RawQuery), "m3u8") {
		return "m3u8"
	}
	return ""
}
