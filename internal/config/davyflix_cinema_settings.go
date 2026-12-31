package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// DavyFlix's cinema mode ("Bioscoopstand", internal/davyflixcinema): the
// server tells Home Assistant when a chosen screen plays, pauses, reaches the
// credits or stops, so its lamps can follow.
const (
	// DavyFlixCinemaWebhookSettingKey is the Home Assistant webhook URL. Who
	// knows it can trigger the automation, so it is stored as a secret.
	DavyFlixCinemaWebhookSettingKey = "davyflix_cinema.webhook_url"
	// DavyFlixCinemaDevicesSettingKey lists the screens, as a JSON array of
	// DavyFlixCinemaDevice. Only these are reported: another household on the
	// server must not dim anyone's lamps.
	DavyFlixCinemaDevicesSettingKey = "davyflix_cinema.devices"
)

const maxDavyFlixCinemaDevices = 50

// DavyFlixCinemaDevice is a screen cinema mode follows. Name is what the
// administrator saw when choosing it.
type DavyFlixCinemaDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ParseDavyFlixCinemaDevices reads the stored list.
func ParseDavyFlixCinemaDevices(value string) ([]DavyFlixCinemaDevice, error) {
	devices := []DavyFlixCinemaDevice{}
	if strings.TrimSpace(value) == "" {
		return devices, nil
	}
	if err := json.Unmarshal([]byte(value), &devices); err != nil {
		return nil, fmt.Errorf("%s must be a JSON array of {id, name}", DavyFlixCinemaDevicesSettingKey)
	}
	if len(devices) > maxDavyFlixCinemaDevices {
		return nil, fmt.Errorf("%s holds at most %d screens", DavyFlixCinemaDevicesSettingKey, maxDavyFlixCinemaDevices)
	}
	for _, d := range devices {
		if d.ID == "" || len(d.ID) > 200 || len(d.Name) > 400 {
			return nil, fmt.Errorf("%s must be a JSON array of {id, name}", DavyFlixCinemaDevicesSettingKey)
		}
	}
	return devices, nil
}

func normalizeDavyFlixCinemaDevices(value string) (string, error) {
	devices, err := ParseDavyFlixCinemaDevices(value)
	if err != nil || len(devices) == 0 {
		return "", err
	}
	out, _ := json.Marshal(devices) // plain strings always encode
	return string(out), nil
}

// normalizeDavyFlixCinemaWebhook accepts a Home Assistant webhook URL. Its
// error never repeats the value.
func normalizeDavyFlixCinemaWebhook(value string) (string, error) {
	if value = strings.TrimSpace(value); value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || strings.TrimSuffix(u.Scheme, "s") != "http" || u.Host == "" || u.User != nil ||
		len(strings.TrimPrefix(u.Path, "/api/webhook/")) < 8 || !strings.HasPrefix(u.Path, "/api/webhook/") {
		return "", errors.New(DavyFlixCinemaWebhookSettingKey + " must be a Home Assistant webhook address: http(s)://<home assistant>/api/webhook/<id>")
	}
	return u.String(), nil
}
