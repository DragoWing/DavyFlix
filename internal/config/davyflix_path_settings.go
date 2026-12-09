package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Silo-Server/silo-server/internal/davyflixpaths"
)

// DavyFlixPathSettingRewrites returns stored path settings that still name an
// old brand's default directory (/var/lib/vio/..., /tmp/silo-transcode, ...)
// together with the directory now in use, so startup can store the DavyFlix
// name in their place. A value already equal to the directory in use, or a
// path the operator chose, is left alone.
//
// DavyFlix: the server already resolves these values to the directory in use
// (davyflixpaths); this only makes Admin → Settings show it. Once a compose
// file mounts /var/lib/davyflix/... the stored /var/lib/vio/... values become
// /var/lib/davyflix/...; with an old compose file they stay as they are.
func DavyFlixPathSettingRewrites(stored map[string]string) map[string]string {
	out := map[string]string{}
	rewrite := func(key string, legacy []string, inUse string) {
		v := strings.TrimSpace(stored[key])
		if v != "" && davyflixpaths.IsOneOf(v, legacy) && filepath.Clean(v) != filepath.Clean(inUse) {
			out[key] = inUse
		}
	}
	rewrite("artwork.local_path", legacyArtworkLocalPaths, DefaultArtworkLocalPath)
	rewrite(playbackTranscodeDirSettingKey, legacyTranscodeDirs, DefaultTranscodeDir)
	rewrite(downloadArtifactDirSettingKey,
		davyflixpaths.SiblingDirs(davyflixpaths.TmpRoot, "download-artifacts"),
		davyflixpaths.SiblingDir(davyflixpaths.TmpRoot, "download-artifacts"))

	// The Jellyfin web client: web_dir points at the installed files inside
	// the install root. Both move together, and only when the installed files
	// are reachable under the new root, so the client never goes missing.
	installs := davyflixpaths.LibDirs("compat/jellyfin-web")
	install := strings.TrimSpace(stored["jellyfin_compat.web_install_dir"])
	webDir := strings.TrimSpace(stored["jellyfin_compat.web_dir"])
	for _, old := range installs {
		if filepath.Clean(old) == filepath.Clean(DefaultJellyfinWebInstallDir) {
			continue
		}
		installMatches := install != "" && filepath.Clean(install) == filepath.Clean(old)
		rel, relErr := filepath.Rel(old, webDir)
		webMatches := webDir != "" && relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		if !installMatches && !webMatches {
			continue
		}
		if webMatches {
			moved := filepath.Join(DefaultJellyfinWebInstallDir, rel)
			if _, err := os.Stat(moved); err != nil {
				break // installed files are not under the new root: keep both
			}
			out["jellyfin_compat.web_dir"] = moved
		}
		if installMatches {
			out["jellyfin_compat.web_install_dir"] = DefaultJellyfinWebInstallDir
		}
		break
	}
	return out
}
