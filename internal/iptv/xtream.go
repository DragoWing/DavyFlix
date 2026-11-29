package iptv

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// flexString decodes the JSON string, number, bool, or null values Xtream
// panels use interchangeably for the same field.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(strings.Trim(string(b), `"`))
	return nil
}

type xtreamAccount struct {
	UserInfo struct {
		Auth           flexString `json:"auth"`
		Status         flexString `json:"status"`
		ExpDate        flexString `json:"exp_date"`
		MaxConnections flexString `json:"max_connections"`
		ActiveCons     flexString `json:"active_cons"`
		Message        flexString `json:"message"`
	} `json:"user_info"`
}

type xtreamCategory struct {
	ID   flexString `json:"category_id"`
	Name flexString `json:"category_name"`
}

type xtreamStream struct {
	Num        flexString `json:"num"`
	Name       flexString `json:"name"`
	StreamType flexString `json:"stream_type"`
	StreamID   flexString `json:"stream_id"`
	Icon       flexString `json:"stream_icon"`
	EPGID      flexString `json:"epg_channel_id"`
	CategoryID flexString `json:"category_id"`
}

// Account is what a provider reports about the profile's subscription.
type Account struct {
	Status         string
	ExpiresAt      *time.Time
	MaxConnections int
	ActiveCons     int
}

func (s *Source) playerAPI(action string) string {
	q := url.Values{"username": {s.Username}, "password": {s.Password}}
	if action != "" {
		q.Set("action", action)
	}
	return s.ServerURL + "/player_api.php?" + q.Encode()
}

// xtreamAccountInfo authenticates against the panel.
func (f *fetcher) xtreamAccountInfo(ctx context.Context, s *Source) (Account, error) {
	var acct xtreamAccount
	if err := f.getJSON(ctx, s.playerAPI(""), 1<<20, &acct); err != nil {
		return Account{}, err
	}
	info := acct.UserInfo
	if info.Auth != "1" && !strings.EqualFold(string(info.Auth), "true") {
		msg := strings.TrimSpace(string(info.Message))
		if msg == "" {
			msg = "the provider rejected the username or password"
		}
		return Account{}, fmt.Errorf("%w: %s", ErrUpstream, msg)
	}
	out := Account{Status: string(info.Status)}
	if secs, err := strconv.ParseInt(string(info.ExpDate), 10, 64); err == nil && secs > 0 {
		t := time.Unix(secs, 0).UTC()
		out.ExpiresAt = &t
	}
	out.MaxConnections, _ = strconv.Atoi(string(info.MaxConnections))
	out.ActiveCons, _ = strconv.Atoi(string(info.ActiveCons))
	if strings.EqualFold(out.Status, "expired") || strings.EqualFold(out.Status, "banned") || strings.EqualFold(out.Status, "disabled") {
		return out, fmt.Errorf("%w: subscription is %s", ErrUpstream, strings.ToLower(out.Status))
	}
	return out, nil
}

// xtreamLineup reads the panel's live categories and streams.
func (f *fetcher) xtreamLineup(ctx context.Context, s *Source) (Lineup, error) {
	var cats []xtreamCategory
	if err := f.getJSON(ctx, s.playerAPI("get_live_categories"), 8<<20, &cats); err != nil {
		return Lineup{}, err
	}
	var streams []xtreamStream
	if err := f.getJSON(ctx, s.playerAPI("get_live_streams"), 96<<20, &streams); err != nil {
		return Lineup{}, err
	}
	var l Lineup
	known := map[string]bool{}
	for _, c := range cats {
		id := "x" + string(c.ID)
		if known[id] {
			continue
		}
		known[id] = true
		l.Categories = append(l.Categories, Category{ID: id, Name: strings.TrimSpace(string(c.Name))})
	}
	base := s.ServerURL + "/live/" + url.PathEscape(s.Username) + "/" + url.PathEscape(s.Password) + "/"
	for _, st := range streams {
		if st.StreamID == "" {
			continue
		}
		if t := strings.ToLower(string(st.StreamType)); t != "" && t != "live" && t != "created_live" && t != "radio_streams" {
			continue
		}
		catID := "x" + string(st.CategoryID)
		if !known[catID] {
			catID = "x"
			if !known[catID] {
				known[catID] = true
				l.Categories = append(l.Categories, Category{ID: catID, Name: "Overig"})
			}
		}
		ch := Channel{
			ID:           "x" + string(st.StreamID),
			Name:         strings.TrimSpace(string(st.Name)),
			LogoURL:      strings.TrimSpace(string(st.Icon)),
			CategoryID:   catID,
			EPGChannelID: strings.TrimSpace(string(st.EPGID)),
			URL:          base + url.PathEscape(string(st.StreamID)) + ".m3u8",
			Ext:          "m3u8",
			TSURL:        base + url.PathEscape(string(st.StreamID)) + ".ts",
		}
		ch.Number, _ = strconv.Atoi(string(st.Num))
		l.Channels = append(l.Channels, ch)
	}
	l.finish()
	return l, nil
}
