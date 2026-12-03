package handlers

import (
	"regexp"
	"strings"
)

// osHashPattern matches an OpenSubtitles movie hash: 16 hex digits.
var osHashPattern = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)

// subtitleMatchSource returns the name to read release tags from (source,
// group, resolution, codecs) and the OpenSubtitles hash to search with. A
// virtual (AIOStreams) row has no real file name, so its resolved release name
// and the addon's video hash stand in for them; without those the provider
// cannot prefer a subtitle timed for the release that plays. DavyFlix fork.
func subtitleMatchSource(meta *MediaFileMetadata) (string, string) {
	source, hash := meta.FilePath, meta.FileHash
	if release := strings.TrimSpace(meta.ReleaseName); release != "" && isVirtualSubtitlePath(meta.FilePath) {
		source = release
	}
	if hash == "" {
		if candidate := strings.TrimSpace(meta.ProviderVideoHash); osHashPattern.MatchString(candidate) {
			hash = strings.ToLower(candidate)
		}
	}
	return source, hash
}

func isVirtualSubtitlePath(path string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(path)), "virtual://")
}
