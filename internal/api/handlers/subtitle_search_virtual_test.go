package handlers

import "testing"

func TestSubtitleMatchSource(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name               string
		meta               MediaFileMetadata
		wantName, wantHash string
	}{
		{
			name:     "local file keeps its own name and hash",
			meta:     MediaFileMetadata{FilePath: "/media/Film.2024.1080p.BluRay.x264-GRP.mkv", FileHash: "8e245d9679d31e12", ReleaseName: "Other.WEB-DL-X", ProviderVideoHash: "0000000000000001"},
			wantName: "/media/Film.2024.1080p.BluRay.x264-GRP.mkv", wantHash: "8e245d9679d31e12",
		},
		{
			name:     "virtual row uses the resolved release and addon hash",
			meta:     MediaFileMetadata{FilePath: "virtual://movie/tt123", ReleaseName: "Film.2024.2160p.WEB-DL.DDP5.1-FLUX", ProviderVideoHash: "8E245D9679D31E12"},
			wantName: "Film.2024.2160p.WEB-DL.DDP5.1-FLUX", wantHash: "8e245d9679d31e12",
		},
		{
			name:     "malformed addon hash is ignored",
			meta:     MediaFileMetadata{FilePath: "virtual://movie/tt123", ProviderVideoHash: "not-a-hash"},
			wantName: "virtual://movie/tt123", wantHash: "",
		},
	}
	for _, tc := range cases {
		gotName, gotHash := subtitleMatchSource(&tc.meta)
		if gotName != tc.wantName || gotHash != tc.wantHash {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.name, gotName, gotHash, tc.wantName, tc.wantHash)
		}
	}
}
