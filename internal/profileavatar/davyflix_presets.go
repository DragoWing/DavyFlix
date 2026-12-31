package profileavatar

import (
	"hash/fnv"
	"slices"
	"strings"

	"github.com/Silo-Server/silo-server/internal/userstore"
)

// DavyFlix fork: the built-in avatar pictures, and the one a profile gets while
// it has not chosen or uploaded an avatar itself.
//
// The pictures are PNG files in web/public/profile-avatars, drawn by
// web/scripts/generate-davyflix-avatars.mjs. The Android apps only show preset
// ids that start with "farm-" and only load them from
// /profile-avatars/<id>.png, so every id has that shape.

// DavyFlixPresetPrefix starts the id of every DavyFlix preset.
const DavyFlixPresetPrefix = "farm-davyflix-"

// DavyFlixPreset is one built-in avatar.
type DavyFlixPreset struct {
	Name, English, Dutch string
}

// ID is the preset's id, as a profile refers to it after "preset:".
func (p DavyFlixPreset) ID() string { return DavyFlixPresetPrefix + p.Name }

// Label is the preset's name in Dutch or English.
func (p DavyFlixPreset) Label(dutch bool) string { return pick(dutch, p.Dutch, p.English) }

// DavyFlixPresetGroup is one category of the avatar picker.
type DavyFlixPresetGroup struct {
	ID, English, Dutch string
	Presets            []DavyFlixPreset
}

// Label is the category's name in Dutch or English.
func (g DavyFlixPresetGroup) Label(dutch bool) string { return pick(dutch, g.Dutch, g.English) }

func pick(dutch bool, nl, en string) string {
	if dutch {
		return nl
	}
	return en
}

// DavyFlixPresetGroups lists every built-in avatar in picker order. The default
// of a profile depends on this order, so add new avatars knowing that profiles
// without a chosen avatar may then get another one.
var DavyFlixPresetGroups = []DavyFlixPresetGroup{
	{ID: "screen", English: "Movies and series", Dutch: "Films en series", Presets: []DavyFlixPreset{
		{"vampire", "Vampire", "Vampier"}, {"zombie", "Zombie", "Zombie"}, {"mummy", "Mummy", "Mummie"},
		{"werewolf", "Werewolf", "Weerwolf"}, {"witch", "Witch", "Heks"}, {"clown", "Clown", "Clown"},
		{"detective", "Detective", "Detective"}, {"agent", "Secret agent", "Geheim agent"}, {"gangster", "Gangster", "Gangster"},
		{"bandit", "Bank robber", "Bankrover"}, {"chemist", "Chemist", "Scheikundige"}, {"doctor", "Surgeon", "Chirurg"},
		{"knight", "Knight", "Ridder"}, {"queen", "Queen", "Koningin"}, {"dragon", "Dragon", "Draak"},
		{"viking", "Viking", "Viking"}, {"samurai", "Samurai", "Samoerai"}, {"elf", "Elf", "Elf"},
		{"spacepilot", "Space pilot", "Ruimtepiloot"}, {"cyborg", "Cyborg", "Cyborg"}, {"explorer", "Adventurer", "Avonturier"},
		{"cowboy", "Cowboy", "Cowboy"}, {"racer", "Racing driver", "Coureur"}, {"mermaid", "Mermaid", "Zeemeermin"},
	}},
	{ID: "animals", English: "Animals", Dutch: "Dieren", Presets: []DavyFlixPreset{
		{"fox", "Fox", "Vos"}, {"cat", "Cat", "Kat"}, {"bear", "Bear", "Beer"},
		{"dog", "Dog", "Hond"}, {"bunny", "Bunny", "Konijn"}, {"owl", "Owl", "Uil"},
		{"frog", "Frog", "Kikker"}, {"penguin", "Penguin", "Pinguïn"}, {"panda", "Panda", "Panda"},
		{"lion", "Lion", "Leeuw"}, {"koala", "Koala", "Koala"}, {"dino", "Dino", "Dino"},
	}},
	{ID: "movies", English: "Movie night", Dutch: "Filmavond", Presets: []DavyFlixPreset{
		{"popcorn", "Popcorn", "Popcorn"}, {"clapper", "Clapperboard", "Filmklapper"}, {"robot", "Robot", "Robot"},
		{"ghost", "Ghost", "Spook"}, {"alien", "Alien", "Alien"}, {"astronaut", "Astronaut", "Astronaut"},
		{"ninja", "Ninja", "Ninja"}, {"pirate", "Pirate", "Piraat"}, {"wizard", "Wizard", "Tovenaar"},
		{"monster", "Monster", "Monster"}, {"hero", "Superhero", "Superheld"}, {"unicorn", "Unicorn", "Eenhoorn"},
	}},
}

// DavyFlixGeneratedStyle is a DiceBear style the pickers offer next to the
// built-in avatars. It is never a default.
type DavyFlixGeneratedStyle struct{ ID, Label string }

// DavyFlixGeneratedStyles lists those styles in picker order.
var DavyFlixGeneratedStyles = []DavyFlixGeneratedStyle{
	{ID: "bottts-neutral", Label: "Bottts Neutral"},
	{ID: "fun-emoji", Label: "Fun Emoji"},
}

// DavyFlixGeneratedSeeds are the avatars the apps offer of each generated style.
// The website makes up more of them.
var DavyFlixGeneratedSeeds = []string{
	"cosmic-otter", "jelly-rocket", "starlight-fox", "mango-cookie", "bubble-gecko", "neon-bunny",
	"marble-penguin", "comet-puffin", "snappy-tiger", "pepper-panda", "glimmer-saturn", "ripple-wizard",
	"pocket-skater", "candy-nebula", "ember-robot", "mochi-pirate", "sprout-meteor", "twinkle-sprite",
	"whiz-pebble", "plasma-nova", "mint-dragon", "velvet-donut", "crunchy-parrot", "sunbeam-panther",
}

// Preset returns the id and picture URL of the style's avatar for seed.
func (s DavyFlixGeneratedStyle) Preset(seed string) (id, url string) {
	return "dicebear:" + s.ID + ":" + seed, diceBearAvatarURL(s.ID, seed)
}

// davyFlixPresetIDs holds every id of DavyFlixPresetGroups, in order.
var davyFlixPresetIDs = func() []string {
	var ids []string
	for _, group := range DavyFlixPresetGroups {
		for _, preset := range group.Presets {
			ids = append(ids, preset.ID())
		}
	}
	return ids
}()

// IsDavyFlixPreset reports whether id names a DavyFlix preset.
func IsDavyFlixPreset(id string) bool { return slices.Contains(davyFlixPresetIDs, id) }

// DavyFlixPresetURL is the public path of a DavyFlix preset's picture.
func DavyFlixPresetURL(id string) string { return "/profile-avatars/" + id + ".png" }

// WithDavyFlixDefaults returns an account's profiles with a built-in avatar on
// every one that has none. Nothing is stored: a chosen or uploaded avatar always
// wins, and removing it brings the default back. The default follows from the
// profile's id, so it is the same on every device and server. Two profiles of
// one account only share a default when all pictures are taken; the older
// profile keeps its picture. household must hold the account's whole household.
func WithDavyFlixDefaults(household []userstore.Profile) []userstore.Profile {
	out := slices.Clone(household)
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if c := strings.Compare(out[a].CreatedAt, out[b].CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(out[a].ID, out[b].ID)
	})
	used := make(map[int]bool, len(out))
	for _, i := range order {
		// A profile that has an avatar still holds its default, so that choosing
		// one never changes another profile's picture.
		pick := defaultPreset(out[i].ID)
		for range davyFlixPresetIDs {
			if !used[pick] {
				break
			}
			pick = (pick + 1) % len(davyFlixPresetIDs)
		}
		used[pick] = true
		if strings.TrimSpace(out[i].Avatar) == "" {
			out[i].Avatar = PresetPrefix + davyFlixPresetIDs[pick]
		}
	}
	return out
}

func defaultPreset(profileID string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(profileID))
	return int(h.Sum32() % uint32(len(davyFlixPresetIDs))) //nolint:gosec // a short fixed list
}
