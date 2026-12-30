package apiv2

import (
	"context"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/davyflixstarts"
)

// DavyFlix fork: how long the latest starts took, per step (Admin → Insights →
// Playback). See internal/davyflixstarts.

// AdminDavyFlixStart is one start of a virtual title.
type AdminDavyFlixStart struct {
	AttemptID  string  `json:"attempt_id"`
	StartedAt  Instant `json:"started_at"`
	UserID     ID      `json:"user_id"`
	Client     string  `json:"client,omitempty" example:"DavyFlix Android TV"`
	ContentID  string  `json:"content_id"`
	Title      string  `json:"title,omitempty" example:"American Horror Story S01E03"`
	Live       bool    `json:"live,omitempty" doc:"The title is on a DavyFlix Live channel"`
	Version    string  `json:"version,omitempty" doc:"The release that was played"`
	Resolution string  `json:"resolution,omitempty" example:"1080p"`
	SizeBytes  int64   `json:"size_bytes,omitempty"`
	Prepared   bool    `json:"prepared" doc:"The server had listed and probed the stream before the viewer pressed Play"`
	ServerMS   int64   `json:"server_ms" doc:"From the start request to the playback plan"`
	ListingMS  int64   `json:"listing_ms" doc:"Asking the provider for streams"`
	LinkMS     int64   `json:"link_ms" doc:"Resolving the chosen stream"`
	ProbeMS    int64   `json:"probe_ms" doc:"Reading the stream's tracks"`
	Delivery   string  `json:"delivery,omitempty" example:"original_http" doc:"How the stream is sent: as it is, repackaged or transcoded"`
	Reason     string  `json:"decision_reason,omitempty" doc:"Why the server chose that delivery, or without one why it did not start the title"`

	Video string `json:"video,omitempty" example:"hevc, hdr10" doc:"The codec and dynamic range of the played version"`

	VersionSearch *AdminDavyFlixVersionSearch `json:"version_search,omitempty" doc:"Set when the device could not play the default version as it is: the search for another version"`

	Steps []AdminDavyFlixStartStep `json:"steps" nullable:"false" doc:"The stages of server_ms that took noticeable time, in order. A stage and its own parts are both listed"`

	Requests []AdminDavyFlixStartRequest `json:"requests" nullable:"false" doc:"The first reads of the film by the player, in order. Only for a film that is sent as it is"`

	Preparation []AdminDavyFlixPrepareStep `json:"preparation" nullable:"false" doc:"What was done for this title before the viewer pressed Play, oldest first; empty when nothing was"`

	FirstFrameMS *int64 `json:"first_frame_ms,omitempty" doc:"From pressing Play to the first picture, measured by the client; absent until it reports"`
}

// AdminDavyFlixPrepareStep is one stage of preparing a title before Play.
type AdminDavyFlixPrepareStep struct {
	Stage        string `json:"stage" enum:"asked,started,listed,checked,ready,failed,no_budget" doc:"checked: the version known before the new listing was checked"`
	BeforeMS     int64  `json:"before_ms" doc:"How long before Play this stage was reached"`
	OtherVersion bool   `json:"other_version" doc:"It was about another version than the one that was played"`
	Reason       string `json:"reason,omitempty" doc:"Why it failed, as the server's log names it"`
}

// AdminDavyFlixVersionSearch is the search for a version the device plays as it is.
type AdminDavyFlixVersionSearch struct {
	Picked   bool `json:"picked" doc:"The viewer picked this version, so no other was searched"`
	Listed   int  `json:"listed" doc:"The other versions of the title"`
	Eligible int  `json:"eligible" doc:"Those of the same resolution and audio language"`
	Opened   int  `json:"opened" doc:"Those that were opened to check them"`

	Checked []AdminDavyFlixCheckedVersion `json:"checked" nullable:"false" doc:"The considered versions, with what came of each"`
}

// AdminDavyFlixCheckedVersion is another version and what came of it.
type AdminDavyFlixCheckedVersion struct {
	Video     string `json:"video,omitempty" example:"hevc, hdr10" doc:"The codec and dynamic range; absent when they were not read"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	Result    string `json:"result" enum:"plays,converts,unplayable,lacks_subtitle,worse,unavailable" doc:"worse means another resolution or audio language"`
	Detail    string `json:"detail,omitempty" doc:"The reason behind the result"`
}

// AdminDavyFlixStartStep is one stage of a start.
type AdminDavyFlixStartStep struct {
	Name string `json:"name" example:"transport_readiness"`
	MS   int64  `json:"ms"`
}

// AdminDavyFlixStartRequest is one read of the film by the player.
type AdminDavyFlixStartRequest struct {
	AfterMS   int64  `json:"after_ms" doc:"From the playback plan to this request"`
	Range     string `json:"range,omitempty" example:"bytes=0-" doc:"The asked byte range"`
	ResolveMS int64  `json:"resolve_ms" doc:"The part of wait_ms before the server asked the provider"`
	WaitMS    *int64 `json:"wait_ms,omitempty" doc:"From this request to its first bytes; absent when they never came"`
}

// AdminDavyFlixStartList lists the latest starts of virtual titles on this
// server process, newest first. It starts empty after a restart.
type AdminDavyFlixStartList struct {
	Items []AdminDavyFlixStart `json:"items" nullable:"false"`
}

// AdminDavyFlixStartsOutput is the listAdminDavyFlixStarts response.
type AdminDavyFlixStartsOutput struct {
	Body AdminDavyFlixStartList
}

func registerDavyFlixStartTimes(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/admin/davyflix/start-times", "listAdminDavyFlixStarts", tagDavyFlixPresence,
			"List how long the latest starts took and where the time went (DavyFlix)."),
		Class: ClassActingAdmin, ServiceBacked: true,
	}, reg.listAdminDavyFlixStarts)
}

func (reg *Registry) listAdminDavyFlixStarts(_ context.Context, _ *struct{}) (*AdminDavyFlixStartsOutput, error) {
	starts := davyflixstarts.Default.Latest()
	items := make([]AdminDavyFlixStart, 0, len(starts))
	for _, s := range starts {
		item := AdminDavyFlixStart{
			AttemptID: s.AttemptID, StartedAt: NewInstant(s.At), UserID: IDFromInt(int64(s.UserID)),
			Client: s.Client, ContentID: s.ContentID, Title: s.Title, Live: s.Live, Prepared: s.Prepared,
			Version: s.Version, Resolution: s.Resolution, SizeBytes: s.Size,
			ServerMS: s.Server.Milliseconds(), ListingMS: s.Listing.Milliseconds(),
			LinkMS: s.Link.Milliseconds(), ProbeMS: s.Probe.Milliseconds(),
			Delivery: s.Delivery, Reason: s.Reason, Video: s.Video, Steps: make([]AdminDavyFlixStartStep, 0, len(s.Steps)),
			Requests: make([]AdminDavyFlixStartRequest, 0, len(s.Requests)),
		}
		if s.Search != nil {
			item.VersionSearch = &AdminDavyFlixVersionSearch{
				Picked: s.Search.Picked, Listed: s.Search.Listed, Eligible: s.Search.Eligible, Opened: s.Search.Opened,
				Checked: make([]AdminDavyFlixCheckedVersion, 0, len(s.Search.Checked)),
			}
			for _, version := range s.Search.Checked {
				item.VersionSearch.Checked = append(item.VersionSearch.Checked, AdminDavyFlixCheckedVersion{
					Video: version.Video, SizeBytes: version.Size, Result: string(version.Result), Detail: version.Detail,
				})
			}
		}
		for _, step := range s.Steps {
			item.Steps = append(item.Steps, AdminDavyFlixStartStep{Name: step.Name, MS: step.Took.Milliseconds()})
		}
		for _, request := range s.Requests {
			read := AdminDavyFlixStartRequest{
				AfterMS: request.At.Sub(s.At).Milliseconds(), Range: request.Range, ResolveMS: request.Resolve.Milliseconds(),
			}
			if request.Wait > 0 {
				ms := request.Wait.Milliseconds()
				read.WaitMS = &ms
			}
			item.Requests = append(item.Requests, read)
		}
		item.Preparation = make([]AdminDavyFlixPrepareStep, 0, len(s.Preparation))
		for _, step := range s.Preparation {
			item.Preparation = append(item.Preparation, AdminDavyFlixPrepareStep{
				Stage: string(step.Stage), BeforeMS: s.At.Add(-s.Server).Sub(step.At).Milliseconds(),
				OtherVersion: step.FileID != 0 && s.FileID != 0 && step.FileID != s.FileID,
				Reason:       step.Reason,
			})
		}
		if s.FirstFrame > 0 {
			ms := s.FirstFrame.Milliseconds()
			item.FirstFrameMS = &ms
		}
		items = append(items, item)
	}
	return &AdminDavyFlixStartsOutput{Body: AdminDavyFlixStartList{Items: items}}, nil
}
