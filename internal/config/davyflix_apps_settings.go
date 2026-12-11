package config

import (
	"fmt"
	"strings"
)

// DavyFlix fork: optional extras for the Android TV download card (web
// "Apps downloaden", internal/davyflixapps). Both are empty by default; the
// card always shows <server>/tv itself.
const (
	// DavyFlixDownloaderCodeSettingKey is a code from the Downloader app
	// (AFTVnews) that points at the TV APK, typed on the TV instead of a URL.
	DavyFlixDownloaderCodeSettingKey = "branding.davyflix_downloader_code"
	// DavyFlixTVShortURLSettingKey is a short link (aftv.news, bit.ly, ...)
	// to the TV APK.
	DavyFlixTVShortURLSettingKey = "branding.davyflix_tv_short_url"
)

func normalizeDavyFlixDownloaderCode(key, value string) (string, error) {
	code := strings.Join(strings.Fields(value), "")
	if code == "" {
		return "", nil
	}
	if len(code) > 12 {
		return "", fmt.Errorf("%s must be at most 12 digits", key)
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("%s must contain only digits", key)
		}
	}
	return code, nil
}

// normalizeDavyFlixShortURL accepts "aftv.news/123456" as well as a full URL.
func normalizeDavyFlixShortURL(key, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if len(value) > 200 || strings.ContainsAny(value, " \t\r\n") {
		return "", fmt.Errorf("%s must be a short link such as https://aftv.news/123456", key)
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	normalized, err := normalizeAdminURL(key, value)
	if err != nil {
		return "", err
	}
	if !strings.Contains(strings.SplitN(strings.SplitN(normalized, "://", 2)[1], "/", 2)[0], ".") {
		return "", fmt.Errorf("%s must be a short link such as https://aftv.news/123456", key)
	}
	return normalized, nil
}
