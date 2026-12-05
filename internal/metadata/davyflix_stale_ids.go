package metadata

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlix: Stale External IDs listed series that were valid and that an admin
// had already matched by hand. Two gaps caused it:
//
//   - A provider can answer HTTP 404 for a valid ID when it has no text in the
//     requested language (TVDB answers a missing translation with 404). That
//     404 was taken as proof the ID is dead.
//   - A manual Match kept a stale row whose value is the item's own identity
//     (its provider anchor or current provider ID), so the row stayed
//     actionable after the admin confirmed that identity.

// davyflixStaleConfirmLanguage is the language a 404 is checked again in
// before the ID is recorded stale: the metadata fallback language, else
// English. Empty when the request already asked in that language.
func (s *MetadataService) davyflixStaleConfirmLanguage(requested string) string {
	if fallback := s.fallbackLanguageFor(requested); fallback != "" {
		return fallback
	}
	if base := baseMetadataLanguage(requested); base != "" && base != "en" {
		return "en"
	}
	return ""
}

// davyflixProviderIDAnswersInOtherLanguage asks the provider once more, in the
// confirm language, after a 404 on a durable provider ID. When the provider
// answers there, the ID is valid: the caller keeps it and does not record it
// stale. The answer itself is not folded in, so text in another language never
// lands as the requested language; the fallback-language pass fills gaps.
func (s *MetadataService) davyflixProviderIDAnswersInOtherLanguage(ctx context.Context, mp MetadataProvider, req MetadataRequest, provider string) bool {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if !isDurableProviderSlug(provider) || strings.TrimSpace(req.ProviderIDs[provider]) == "" {
		return false
	}
	language := s.davyflixStaleConfirmLanguage(req.Language)
	if language == "" {
		return false
	}
	retry := req
	retry.ProviderIDs = copyMap(req.ProviderIDs)
	retry.Language = language
	result, err := mp.GetMetadata(ctx, retry)
	if err != nil || result == nil || !result.HasMetadata {
		return false
	}
	slog.InfoContext(ctx, "metadata: provider 404 was language-specific; keeping provider id", "component", "metadata",
		"provider", provider, "provider_id", req.ProviderIDs[provider],
		"requested_language", req.Language, "confirmed_language", language)
	return true
}

// davyflixDropMatchResolvedStaleIDs removes from values every stale ID a
// manual Match confirmed: a value that is still the matched item's own
// identity and would otherwise stay on the admin's Stale External IDs list.
// Values that are no longer the item's identity stay as negative cache. A
// truly dead ID is recorded again by the next refresh that gets a 404 for it.
func (s *MetadataService) davyflixDropMatchResolvedStaleIDs(ctx context.Context, contentID string, values providerIDValueSet) {
	if len(values) == 0 || s.itemRepo == nil {
		return
	}
	item, err := s.itemRepo.GetByID(ctx, contentID)
	if err != nil || item == nil {
		return
	}
	davyflixDropResolvedStaleValues(item, values)
}

func davyflixDropResolvedStaleValues(item *models.MediaItem, values providerIDValueSet) {
	if item == nil || !strings.EqualFold(strings.TrimSpace(item.Status), string(MatchOutcomeMatched)) {
		return
	}
	for provider, providerIDs := range values {
		for providerID := range providerIDs {
			stale := &models.StaleMediaID{ContentID: item.ContentID, Provider: provider, ProviderID: providerID}
			if IsActionableStaleProviderID(item, stale) {
				values.remove(provider, providerID)
			}
		}
	}
}
