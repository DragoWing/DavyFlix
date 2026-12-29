package apiv2

import (
	"context"
	"net/http"
	"strings"

	"github.com/Silo-Server/silo-server/internal/profileavatar"
)

// DavyFlix fork: the built-in avatars for the picker of the Android apps, in the
// shape the apps already read (Silo's farm avatar catalog).

// ProfileAvatarPreset is one built-in avatar.
type ProfileAvatarPreset struct {
	ID    string `json:"id" doc:"Refer to it as preset:<id> in a profile's avatar" example:"farm-davyflix-fox"`
	Label string `json:"label" example:"Fox"`
	URL   string `json:"url" format:"uri-reference" doc:"Public path of the picture" example:"/profile-avatars/farm-davyflix-fox.png"`
}

// ProfileAvatarCategory is one group of built-in avatars.
type ProfileAvatarCategory struct {
	ID      string                `json:"id" example:"animals"`
	Label   string                `json:"label" example:"Animals"`
	Presets []ProfileAvatarPreset `json:"presets" nullable:"false"`
}

// ProfileAvatarCatalog lists the built-in avatars in picker order.
type ProfileAvatarCatalog struct {
	Categories []ProfileAvatarCategory `json:"categories" nullable:"false"`
}

// ProfileAvatarCatalogInput is the getProfileAvatarCatalog request.
type ProfileAvatarCatalogInput struct {
	Locale string `query:"locale" maxLength:"64" doc:"Language of the labels as a BCP 47 tag: Dutch for nl, English otherwise" example:"nl-NL"`
}

type ProfileAvatarCatalogOutput struct{ Body ProfileAvatarCatalog }

func registerDavyFlixAvatars(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/profiles/avatar-catalog", "getProfileAvatarCatalog", "profiles",
			"List the built-in profile avatars (DavyFlix)."),
		Class: ClassProfileScoped, ProfileOptional: true,
	}, func(_ context.Context, in *ProfileAvatarCatalogInput) (*ProfileAvatarCatalogOutput, error) {
		locale := strings.ToLower(in.Locale)
		dutch := locale == "nl" || strings.HasPrefix(locale, "nl-")
		out := &ProfileAvatarCatalogOutput{}
		for _, group := range profileavatar.DavyFlixPresetGroups {
			category := ProfileAvatarCategory{ID: group.ID, Label: group.Label(dutch)}
			for _, preset := range group.Presets {
				id := preset.ID()
				category.Presets = append(category.Presets, ProfileAvatarPreset{
					ID: id, Label: preset.Label(dutch), URL: profileavatar.DavyFlixPresetURL(id),
				})
			}
			out.Body.Categories = append(out.Body.Categories, category)
		}
		return out, nil
	})
}
