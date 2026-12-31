package apiv2

import (
	"context"
	"errors"
	"net/http"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/davyflixtips"
)

// DavyFlix fork, "Tip voor jou": a profile recommends a title to other
// profiles. See internal/davyflixtips.

const pathDavyFlixTips = Prefix + "/davyflix/tips"

// DavyFlixTipsService stores and reads tips (*davyflixtips.Service).
type DavyFlixTipsService interface {
	Recipients(ctx context.Context, from davyflixtips.Sender) ([]davyflixtips.Recipient, error)
	Send(ctx context.Context, from davyflixtips.Sender, itemID string, to []davyflixtips.Profile, message string) ([]davyflixtips.Recipient, error)
	Received(ctx context.Context, p davyflixtips.Profile, itemID string) ([]davyflixtips.Tip, error)
	Dismiss(ctx context.Context, p davyflixtips.Profile, itemID string) error
}

// DavyFlixTipRecipient is a profile the active profile may send a tip to.
type DavyFlixTipRecipient struct {
	UserID    ID     `json:"user_id" example:"1"`
	ProfileID string `json:"profile_id" example:"p-1"`
	Name      string `json:"name" example:"Laura"`
	Household bool   `json:"household" doc:"Whether the profile is on the same account" example:"true"`
}

func davyflixTipRecipients(in []davyflixtips.Recipient) []DavyFlixTipRecipient {
	out := make([]DavyFlixTipRecipient, 0, len(in))
	for _, r := range in {
		out = append(out, DavyFlixTipRecipient{UserID: IDFromInt(int64(r.UserID)), ProfileID: r.ProfileID, Name: r.Name, Household: r.Household})
	}
	return out
}

type DavyFlixTipRecipientsOutput struct {
	Body Collection[DavyFlixTipRecipient]
}

// DavyFlixTipTo names one recipient.
type DavyFlixTipTo struct {
	UserID    ID     `json:"user_id" example:"1"`
	ProfileID string `json:"profile_id" minLength:"1" maxLength:"128" example:"p-1"`
}

// DavyFlixTipSend is a tip to send.
type DavyFlixTipSend struct {
	ItemID     ID              `json:"item_id" doc:"The title; an episode or season is sent as its series" example:"movie:heat-1995"`
	Recipients []DavyFlixTipTo `json:"recipients" minItems:"1" maxItems:"20" doc:"Who gets it, each at most once"`
	Message    string          `json:"message,omitempty" maxLength:"200" example:"Deze moet je echt zien!"`
}

type DavyFlixTipSendInput struct{ Body DavyFlixTipSend }

// DavyFlixTipSent is the outcome of sending a tip.
type DavyFlixTipSent struct {
	Skipped []DavyFlixTipRecipient `json:"skipped" nullable:"false" doc:"Recipients that got nothing, because their profile may not open the title"`
}

type DavyFlixTipSentOutput struct{ Body DavyFlixTipSent }

// DavyFlixTip is a tip the active profile received.
type DavyFlixTip struct {
	ItemID   string  `json:"item_id" example:"movie:heat-1995"`
	FromName string  `json:"from_name" doc:"Name of the profile that sent it" example:"Davy"`
	Message  string  `json:"message" doc:"Empty when it came without one" example:"Deze moet je echt zien!"`
	SentAt   Instant `json:"sent_at"`
}

type DavyFlixTipsInput struct {
	ItemID string `query:"item_id" maxLength:"200" doc:"Only the tips for this title" example:"movie:heat-1995"`
}

type DavyFlixTipsOutput struct{ Body Collection[DavyFlixTip] }

type DavyFlixTipInput struct {
	ItemID ID `path:"item_id" doc:"Catalog item identifier" example:"movie:heat-1995"`
}

func registerDavyFlixTips(reg *Registry) {
	op := func(method, path, id, summary string) Operation {
		return Operation{Operation: humaOp(method, path, id, tagDavyFlixPresence, summary), Class: ClassProfileScoped, ServiceBacked: true}
	}
	Register(reg, op(http.MethodGet, pathDavyFlixTips+"/recipients", "listDavyFlixTipRecipients",
		"List the profiles the active profile may recommend a title to (DavyFlix): those on its account, and those of other accounts when it is the administrator or the server allows it."), reg.listDavyFlixTipRecipients)
	Register(reg, op(http.MethodGet, pathDavyFlixTips, "listDavyFlixTips",
		"List the titles other profiles recommended to the active profile, newest first (DavyFlix). A tip leaves the list when the title is watched, dismissed, or after 90 days."), reg.listDavyFlixTips)
	send := op(http.MethodPost, pathDavyFlixTips, "sendDavyFlixTip",
		"Recommend a title to other profiles (DavyFlix). Each gets a notification and a row on Home. Sending the same title to the same profile again replaces the message.")
	send.RetrySafety = RetrySafetyNaturalIdempotent
	Register(reg, send, reg.sendDavyFlixTip)
	dismiss := op(http.MethodDelete, pathDavyFlixTips+"/{item_id}", "dismissDavyFlixTip",
		"Remove the tips for a title from the active profile's home screen (DavyFlix).")
	dismiss.DefaultStatus = http.StatusNoContent
	dismiss.RetrySafety = RetrySafetyNaturalIdempotent
	Register(reg, dismiss, reg.dismissDavyFlixTip)
}

// davyflixTips answers the service and the active profile.
func (reg *Registry) davyflixTips(ctx context.Context) (DavyFlixTipsService, davyflixtips.Profile, *Problem) {
	claims, profile := claimsFrom(ctx), profileFrom(ctx)
	if claims == nil || profile == "" {
		return nil, davyflixtips.Profile{}, NewProblem(TypeAuthenticationRequired, "Authentication is required.")
	}
	if reg.deps.DavyFlixTips == nil {
		return nil, davyflixtips.Profile{}, unavailable("tips")
	}
	return reg.deps.DavyFlixTips, davyflixtips.Profile{UserID: claims.UserID, ProfileID: profile}, nil
}

func davyflixTipSender(ctx context.Context, p davyflixtips.Profile) (davyflixtips.Sender, *Problem) {
	admin, err := apimw.ActingAdmin(ctx)
	if err != nil {
		return davyflixtips.Sender{}, serviceProblem(err)
	}
	return davyflixtips.Sender{Profile: p, Admin: admin}, nil
}

func (reg *Registry) listDavyFlixTipRecipients(ctx context.Context, _ *struct{}) (*DavyFlixTipRecipientsOutput, error) {
	tips, profile, problem := reg.davyflixTips(ctx)
	if problem != nil {
		return nil, problem
	}
	sender, problem := davyflixTipSender(ctx, profile)
	if problem != nil {
		return nil, problem
	}
	recipients, err := tips.Recipients(ctx, sender)
	if err != nil {
		return nil, serviceProblem(err)
	}
	return &DavyFlixTipRecipientsOutput{Body: NewCollection(davyflixTipRecipients(recipients))}, nil
}

func (reg *Registry) sendDavyFlixTip(ctx context.Context, in *DavyFlixTipSendInput) (*DavyFlixTipSentOutput, error) {
	tips, profile, problem := reg.davyflixTips(ctx)
	if problem != nil {
		return nil, problem
	}
	sender, problem := davyflixTipSender(ctx, profile)
	if problem != nil {
		return nil, problem
	}
	to := make([]davyflixtips.Profile, 0, len(in.Body.Recipients))
	for _, r := range in.Body.Recipients {
		userID, err := intOfID(r.UserID)
		if err != nil {
			return nil, validationProblem("body.recipients", "invalid", "recipients must name profiles.")
		}
		to = append(to, davyflixtips.Profile{UserID: userID, ProfileID: r.ProfileID})
	}
	skipped, err := tips.Send(ctx, sender, string(in.Body.ItemID), to, in.Body.Message)
	switch {
	case errors.Is(err, davyflixtips.ErrItemNotFound):
		return nil, NewProblem(TypeNotFound, "Title not found")
	case errors.Is(err, davyflixtips.ErrRecipientNotFound), errors.Is(err, davyflixtips.ErrInvalid):
		return nil, validationProblem("body.recipients", "invalid", "recipients must name profiles this profile may send to, each once.")
	case errors.Is(err, davyflixtips.ErrTooMany):
		return nil, NewProblem(TypeRateLimited, "This profile sent too many tips today.").WithRetryAfter(3600)
	case err != nil:
		return nil, serviceProblem(err)
	}
	return &DavyFlixTipSentOutput{Body: DavyFlixTipSent{Skipped: davyflixTipRecipients(skipped)}}, nil
}

func (reg *Registry) listDavyFlixTips(ctx context.Context, in *DavyFlixTipsInput) (*DavyFlixTipsOutput, error) {
	tips, profile, problem := reg.davyflixTips(ctx)
	if problem != nil {
		return nil, problem
	}
	received, err := tips.Received(ctx, profile, in.ItemID)
	if err != nil {
		return nil, serviceProblem(err)
	}
	items := make([]DavyFlixTip, 0, len(received))
	for _, t := range received {
		items = append(items, DavyFlixTip{ItemID: t.ItemID, FromName: t.FromName, Message: t.Message, SentAt: NewInstant(t.CreatedAt)})
	}
	return &DavyFlixTipsOutput{Body: NewCollection(items)}, nil
}

func (reg *Registry) dismissDavyFlixTip(ctx context.Context, in *DavyFlixTipInput) (*struct{}, error) {
	tips, profile, problem := reg.davyflixTips(ctx)
	if problem != nil {
		return nil, problem
	}
	if err := tips.Dismiss(ctx, profile, string(in.ItemID)); err != nil {
		return nil, serviceProblem(err)
	}
	return nil, nil
}
