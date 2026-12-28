package apiv2

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/Silo-Server/silo-server/internal/davyflixpresence"
)

// DavyFlix fork: live online and browsing status per account. Clients send a
// heartbeat every 15 seconds while they are open and on every screen change;
// Admin → Users and the dashboard read it back. See CLAUDE.md, "Live online-
// en bladerstatus", and internal/davyflixpresence.

const (
	tagDavyFlixPresence     = "davyflix"
	pathDavyFlixPresence    = Prefix + "/davyflix/presence"
	pathAdminDavyFlixOnline = Prefix + "/admin/davyflix/presence"
)

// DavyFlixPresenceReport is one heartbeat. Client and device fields fall back
// to the X-Silo-Client and X-Silo-Device-* headers the first-party clients
// send on every request.
type DavyFlixPresenceReport struct {
	Activity       string `json:"activity" enum:"home,browse,detail,search,watching,live_tv,settings,profiles,admin,other" doc:"What the viewer is doing" example:"detail"`
	Label          string `json:"label" maxLength:"300" doc:"Readable status the client composed, shown as is in Admin" example:"Bekijkt details van: American Horror Story"`
	Title          string `json:"title,omitempty" maxLength:"300" doc:"Title of the item, person, channel or search the status is about" example:"American Horror Story"`
	Path           string `json:"path,omitempty" maxLength:"500" doc:"Client route, for diagnostics" example:"/item/abc"`
	ItemID         string `json:"item_id,omitempty" maxLength:"200" doc:"Content id the status is about: the opened or playing title, or the card the focus rests on. The server prepares it for playback" example:"tmdb-tv-1413"`
	FileID         ID     `json:"file_id,omitempty" doc:"The version Play would open on the opened title, or on the next episode of an opened series. The server prepares that version; without it the last played or default one" example:"5123"`
	DeviceID       string `json:"device_id,omitempty" maxLength:"128" doc:"Stable device identifier; falls back to X-Silo-Device-Id, then the login session" example:"8d2f6a4e-3c1b-4e5f-9a7d-0b1c2d3e4f50"`
	DeviceName     string `json:"device_name,omitempty" maxLength:"200" doc:"Device name; falls back to X-Silo-Device-Name" example:"SHIELD Android TV"`
	DevicePlatform string `json:"device_platform,omitempty" maxLength:"80" doc:"Platform; falls back to X-Silo-Device-Platform" example:"Android TV"`
	Client         string `json:"client,omitempty" maxLength:"100" doc:"App name; falls back to X-Silo-Client" example:"DavyFlix Android TV"`
	ClientVersion  string `json:"client_version,omitempty" maxLength:"80" doc:"App version; falls back to X-Silo-Client-Version" example:"1.4.120"`
}

// DavyFlixPresenceInput is the reportDavyFlixPresence request.
type DavyFlixPresenceInput struct {
	Body DavyFlixPresenceReport
}

// DavyFlixPresenceLeaveInput is the leaveDavyFlixPresence request.
type DavyFlixPresenceLeaveInput struct {
	DeviceID string `query:"device_id" maxLength:"128" doc:"Device that goes offline; falls back to X-Silo-Device-Id, then the login session" example:"8d2f6a4e-3c1b-4e5f-9a7d-0b1c2d3e4f50"`
}

// AdminDavyFlixPresence is the latest status of one device of one account.
type AdminDavyFlixPresence struct {
	UserID         ID      `json:"user_id"`
	ProfileID      string  `json:"profile_id,omitempty"`
	ProfileName    string  `json:"profile_name,omitempty"`
	DeviceID       string  `json:"device_id"`
	DeviceName     string  `json:"device_name,omitempty"`
	DevicePlatform string  `json:"device_platform,omitempty"`
	Client         string  `json:"client,omitempty" example:"DavyFlix Web"`
	ClientVersion  string  `json:"client_version,omitempty"`
	Activity       string  `json:"activity" enum:"home,browse,detail,search,watching,live_tv,settings,profiles,admin,other"`
	Label          string  `json:"label" example:"Op het startscherm"`
	Title          string  `json:"title,omitempty"`
	Path           string  `json:"path,omitempty"`
	ItemID         string  `json:"item_id,omitempty"`
	Online         bool    `json:"online" doc:"A heartbeat arrived within online_window_seconds and the device did not sign off"`
	LastSeen       Instant `json:"last_seen" doc:"Latest heartbeat or sign-off"`
	Since          Instant `json:"since" doc:"When the device started its current activity"`
}

// AdminDavyFlixPresenceList lists every device seen in the last 30 days,
// most recently seen first. The list is live state: it starts empty after a
// server restart and fills as clients report again.
type AdminDavyFlixPresenceList struct {
	OnlineWindowSeconds int                     `json:"online_window_seconds" example:"45"`
	ServerTime          Instant                 `json:"server_time"`
	Items               []AdminDavyFlixPresence `json:"items" nullable:"false"`
}

// AdminDavyFlixPresenceOutput is the listAdminDavyFlixPresence response.
type AdminDavyFlixPresenceOutput struct {
	Body AdminDavyFlixPresenceList
}

func registerDavyFlixPresence(reg *Registry) {
	report := humaOp(http.MethodPut, pathDavyFlixPresence, "reportDavyFlixPresence", tagDavyFlixPresence,
		"Report that this client is open and what the viewer is doing (DavyFlix). Clients send it every 15 seconds while open and on every screen change.")
	report.DefaultStatus = http.StatusNoContent
	Register(reg, Operation{
		Operation: report, Class: ClassProfileScoped, ProfileOptional: true, ServiceBacked: true,
		RetrySafety: RetrySafetyNaturalIdempotent,
	}, reg.reportDavyFlixPresence)

	leave := humaOp(http.MethodDelete, pathDavyFlixPresence, "leaveDavyFlixPresence", tagDavyFlixPresence,
		"Mark this client offline now, for example when the app goes to the background or the tab closes (DavyFlix).")
	leave.DefaultStatus = http.StatusNoContent
	Register(reg, Operation{
		Operation: leave, Class: ClassProfileScoped, ProfileOptional: true, ServiceBacked: true,
		RetrySafety: RetrySafetyNaturalIdempotent,
	}, reg.leaveDavyFlixPresence)

	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, pathAdminDavyFlixOnline, "listAdminDavyFlixPresence", tagDavyFlixPresence,
			"List who is online and what they are doing, per device (DavyFlix)."),
		Class: ClassActingAdmin, ServiceBacked: true,
	}, reg.listAdminDavyFlixPresence)
}

func (reg *Registry) reportDavyFlixPresence(ctx context.Context, in *DavyFlixPresenceInput) (*struct{}, error) {
	claims := claimsFrom(ctx)
	if claims == nil || claims.UserID <= 0 {
		return nil, NewProblem(TypeAuthenticationRequired, "Authentication is required.")
	}
	// Viewing as another account is the admin, not that account, online.
	if claims.ImpersonatorUserID != nil {
		return nil, nil
	}
	body := in.Body
	header := func(name string) string {
		if r := requestFrom(ctx); r != nil {
			return strings.TrimSpace(r.Header.Get(name))
		}
		return ""
	}
	pick := func(v, headerName string) string {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
		return header(headerName)
	}
	deviceID := presenceDeviceID(body.DeviceID, header("X-Silo-Device-Id"), claims.SessionID)
	profileID := profileFrom(ctx)
	store := davyflixpresence.Default
	profileName := store.ProfileName(claims.UserID, deviceID, profileID)
	if profileName == "" && profileID != "" && reg.deps.Profiles != nil {
		if p, err := reg.deps.Profiles.GetProfile(ctx, claims.UserID, profileID); err == nil {
			profileName = p.Name
		}
	}
	store.Touch(davyflixpresence.Report{
		UserID:         claims.UserID,
		ProfileID:      profileID,
		ProfileName:    profileName,
		DeviceID:       deviceID,
		DeviceName:     pick(body.DeviceName, "X-Silo-Device-Name"),
		DevicePlatform: pick(body.DevicePlatform, "X-Silo-Device-Platform"),
		Client:         pick(body.Client, "X-Silo-Client"),
		ClientVersion:  pick(body.ClientVersion, "X-Silo-Client-Version"),
		Activity:       body.Activity,
		Label:          body.Label,
		Title:          body.Title,
		Path:           body.Path,
		ItemID:         body.ItemID,
	})
	fileID, err := strconv.Atoi(string(body.FileID))
	if err != nil || fileID < 0 {
		fileID = 0
	}
	reg.prepareFromPresence(ctx, claims.UserID, deviceID, body.Activity, body.ItemID, fileID)
	return nil, nil
}

func (reg *Registry) leaveDavyFlixPresence(ctx context.Context, in *DavyFlixPresenceLeaveInput) (*struct{}, error) {
	claims := claimsFrom(ctx)
	if claims == nil || claims.UserID <= 0 {
		return nil, NewProblem(TypeAuthenticationRequired, "Authentication is required.")
	}
	if claims.ImpersonatorUserID != nil {
		return nil, nil
	}
	header := ""
	if r := requestFrom(ctx); r != nil {
		header = r.Header.Get("X-Silo-Device-Id")
	}
	davyflixpresence.Default.Leave(claims.UserID, presenceDeviceID(in.DeviceID, header, claims.SessionID))
	return nil, nil
}

func (reg *Registry) listAdminDavyFlixPresence(_ context.Context, _ *struct{}) (*AdminDavyFlixPresenceOutput, error) {
	store := davyflixpresence.Default
	now := store.Now()
	entries := store.Snapshot()
	items := make([]AdminDavyFlixPresence, 0, len(entries))
	for _, e := range entries {
		items = append(items, AdminDavyFlixPresence{
			UserID:         IDFromInt(int64(e.UserID)),
			ProfileID:      e.ProfileID,
			ProfileName:    e.ProfileName,
			DeviceID:       e.DeviceID,
			DeviceName:     e.DeviceName,
			DevicePlatform: e.DevicePlatform,
			Client:         e.Client,
			ClientVersion:  e.ClientVersion,
			Activity:       e.Activity,
			Label:          e.Label,
			Title:          e.Title,
			Path:           e.Path,
			ItemID:         e.ItemID,
			Online:         e.Online(now),
			LastSeen:       NewInstant(e.LastSeen),
			Since:          NewInstant(e.Since),
		})
	}
	return &AdminDavyFlixPresenceOutput{Body: AdminDavyFlixPresenceList{
		OnlineWindowSeconds: int(davyflixpresence.OnlineWindow.Seconds()),
		ServerTime:          NewInstant(now),
		Items:               items,
	}}, nil
}

// presenceDeviceID is the body's device, else the header's, else the login
// session, so every signed-in client has its own row.
func presenceDeviceID(body, header, session string) string {
	for _, v := range []string{body, header} {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	if session = strings.TrimSpace(session); session != "" {
		return "session:" + session
	}
	return ""
}
