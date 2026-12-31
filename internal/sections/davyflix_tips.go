package sections

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlixTipsConfig is the config of the row of tips: the titles, in order.
type DavyFlixTipsConfig struct {
	ItemIDs []string `json:"item_ids"`
}

// DavyFlixTipsSection is the home row of the titles other profiles
// recommended to the viewer (internal/davyflixtips).
func DavyFlixTipsSection(title string, itemIDs []string) (ResolvedSection, error) {
	config, err := json.Marshal(DavyFlixTipsConfig{ItemIDs: itemIDs})
	if err != nil {
		return ResolvedSection{}, err
	}
	return ResolvedSection{ID: "davyflix-tips", SectionType: SectionDavyFlixTips, Title: title, ItemLimit: DefaultItemLimit, Config: config}, nil
}

func (f *Fetcher) fetchDavyFlixTips(ctx context.Context, s ResolvedSection, libraryID *int, libraryIDs []int, filter catalog.AccessFilter) ([]*models.MediaItem, int, error) {
	var config DavyFlixTipsConfig
	if err := json.Unmarshal(s.Config, &config); err != nil {
		return nil, 0, fmt.Errorf("decode tips row: %w", err)
	}
	items, err := f.fetchItemsInListOrder(ctx, config.ItemIDs, 0, libraryID, libraryIDs, filter)
	if err != nil {
		return nil, 0, err
	}
	total := len(items)
	if s.ItemLimit > 0 && len(items) > s.ItemLimit {
		items = items[:s.ItemLimit]
	}
	return items, total, nil
}
