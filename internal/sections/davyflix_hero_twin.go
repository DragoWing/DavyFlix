package sections

import "slices"

// davyflixHeroRepeatsRow reports whether another row of the page shows the same
// collection as its hero. Applying a collection starter pack makes such a page: it
// adds a hero of its own for a list that may already be a row. The web shows
// the hero as a banner, but the apps have no banner and show the same row twice.
func davyflixHeroRepeatsRow(rows []ResolvedSection, hero int) bool {
	return slices.ContainsFunc(rows, func(row ResolvedSection) bool {
		return row.ID != rows[hero].ID && davyflixSameList(row, rows[hero])
	})
}

// davyflixSameList reports whether two rows show the same collection. The
// config is not compared whole: the starter pack stores notes of its own in it.
func davyflixSameList(a, b ResolvedSection) bool {
	if a.SectionType != SectionCollection || b.SectionType != SectionCollection {
		return false
	}
	ref := ParseCollectionConfig(a.Config)
	return ref != (SectionCollectionConfig{}) && ref == ParseCollectionConfig(b.Config)
}
