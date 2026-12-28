package sections

import (
	"encoding/json"
	"testing"
)

// The apps have no hero banner, so a hero whose list is also a regular row
// reaches them once; the web keeps both.
func TestDavyFlixForClientDropsHeroThatRepeatsARow(t *testing.T) {
	row := func(id string, kind SectionType, config string, featured bool) ResolvedSection {
		return ResolvedSection{ID: id, SectionType: kind, Config: json.RawMessage(config), Featured: featured}
	}
	packHero := row("hero", SectionCollection, `{"library_collection_id":"c1","generated_source":"template_bundle_featured"}`, true)
	for name, tc := range map[string]struct {
		hero, other ResolvedSection
		appRows     int
	}{
		"same collection":           {packHero, row("r", SectionCollection, `{"library_collection_id":"c1"}`, false), 1},
		"other collection":          {packHero, row("r", SectionCollection, `{"library_collection_id":"c2"}`, false), 2},
		"collections without a ref": {row("hero", SectionCollection, `{}`, true), row("r", SectionCollection, `{}`, false), 2},
		"same recipe":               {row("hero", SectionTrendingDiscover, `{"source":"tmdb","window":"week"}`, true), row("r", SectionTrendingDiscover, `{"window":"week","source":"tmdb"}`, false), 1},
		"same recipe, other week":   {row("hero", SectionTrendingDiscover, `{"window":"week"}`, true), row("r", SectionTrendingDiscover, `{"window":"day"}`, false), 2},
		"no hero":                   {row("a", SectionCollection, `{"library_collection_id":"c1"}`, false), row("r", SectionCollection, `{"library_collection_id":"c1"}`, false), 2},
	} {
		t.Run(name, func(t *testing.T) {
			page := []ResolvedSection{tc.hero, tc.other}
			app := ForClient(page, false)
			if len(app) != tc.appRows || app[len(app)-1].ID != "r" {
				t.Fatalf("app rows = %+v, want %d ending in the regular row", app, tc.appRows)
			}
			if web := ForClient(page, true); len(web) != 2 {
				t.Fatalf("web rows = %d, want 2", len(web))
			}
		})
	}
}
