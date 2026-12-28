package sections

import (
	"encoding/json"
	"reflect"
	"slices"
)

// davyflixHeroRepeatsRow reports whether another row of the page lists the same
// titles as its hero. Applying a collection starter pack makes such a page: it
// adds a hero of its own for a list that may already be a row. The web shows
// the hero as a banner, but the apps have no banner and show the same row twice.
func davyflixHeroRepeatsRow(rows []ResolvedSection, hero int) bool {
	return slices.ContainsFunc(rows, func(row ResolvedSection) bool {
		return row.ID != rows[hero].ID && davyflixSameList(row, rows[hero])
	})
}

// davyflixSameList compares what two rows show, not their title or size. A
// collection row is its collection: the starter pack stores notes of its own
// in the config beside it.
func davyflixSameList(a, b ResolvedSection) bool {
	if a.SectionType != b.SectionType {
		return false
	}
	if a.SectionType == SectionCollection {
		ref := ParseCollectionConfig(a.Config)
		return ref != (SectionCollectionConfig{}) && ref == ParseCollectionConfig(b.Config)
	}
	var left, right map[string]any
	if json.Unmarshal(a.Config, &left) != nil || json.Unmarshal(b.Config, &right) != nil {
		return false
	}
	return len(left) == len(right) && (len(left) == 0 || reflect.DeepEqual(left, right))
}
