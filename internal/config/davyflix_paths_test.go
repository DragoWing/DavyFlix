package config

import "testing"

// An install that recorded or stored an old brand's artwork root must open
// the brand root in use, while any other recorded root stays exactly as is.
func TestDavyFlixArtworkAndTranscodeDefaultsFollowTheBrandInUse(t *testing.T) {
	for _, legacy := range []string{"/var/lib/vio/artwork", "/var/lib/silo/artwork", "/var/lib/davyflix/artwork/"} {
		if got := artworkLocalPath(map[string]string{"artwork.local_path": legacy}); got != DefaultArtworkLocalPath {
			t.Errorf("stored %s: got %s, want %s", legacy, got, DefaultArtworkLocalPath)
		}
		if got := artworkLocalPath(map[string]string{artworkIdentitySettingKey: "local|" + legacy}); got != DefaultArtworkLocalPath {
			t.Errorf("identity %s: got %s, want %s", legacy, got, DefaultArtworkLocalPath)
		}
	}
	if got := artworkLocalPath(map[string]string{artworkIdentitySettingKey: "local|/srv/artwork"}); got != "/srv/artwork" {
		t.Errorf("custom identity: got %s", got)
	}
	if got := artworkLocalPath(map[string]string{"artwork.local_path": "/srv/art"}); got != "/srv/art" {
		t.Errorf("custom path: got %s", got)
	}

	for _, legacy := range []string{"", "/tmp/silo-transcode", "/tmp/vio-transcode/", "/tmp/davyflix-transcode"} {
		if got := transcodeDirSetting(legacy); got != DefaultTranscodeDir {
			t.Errorf("transcode %q: got %s, want %s", legacy, got, DefaultTranscodeDir)
		}
	}
	if got := transcodeDirSetting("/scratch/transcode"); got != "/scratch/transcode" {
		t.Errorf("custom transcode dir: got %s", got)
	}
}

func TestDavyFlixPathSettingRewritesOnlyTouchOldDefaults(t *testing.T) {
	stored := map[string]string{
		"artwork.local_path":              "/var/lib/silo/artwork",
		playbackTranscodeDirSettingKey:    "/tmp/silo-transcode",
		downloadArtifactDirSettingKey:     "/srv/downloads",
		"jellyfin_compat.web_install_dir": "/var/lib/silo/compat/jellyfin-web",
		"jellyfin_compat.web_dir":         "/var/lib/silo/compat/jellyfin-web/current",
	}
	got := DavyFlixPathSettingRewrites(stored)
	if got["artwork.local_path"] != DefaultArtworkLocalPath && DefaultArtworkLocalPath != "/var/lib/silo/artwork" {
		t.Errorf("artwork: %+v", got)
	}
	if got[playbackTranscodeDirSettingKey] != DefaultTranscodeDir && DefaultTranscodeDir != "/tmp/silo-transcode" {
		t.Errorf("transcode: %+v", got)
	}
	if _, ok := got[downloadArtifactDirSettingKey]; ok {
		t.Errorf("custom artifact dir rewritten: %+v", got)
	}
	// The installed web client does not exist under the new root in a test
	// environment, so the Jellyfin pair must stay.
	if _, ok := got["jellyfin_compat.web_dir"]; ok {
		t.Errorf("web_dir rewritten without files at the new root: %+v", got)
	}
	if _, ok := got["jellyfin_compat.web_install_dir"]; ok {
		t.Errorf("web_install_dir rewritten apart from web_dir: %+v", got)
	}
}
