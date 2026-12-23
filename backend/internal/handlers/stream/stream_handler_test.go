package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/go-chi/chi/v5"
)

func TestSignPlaylist(t *testing.T) {
	playlist := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10.0,\nplaylist0.ts\n#EXTINF:10.0,\nplaylist1.ts?x=1\n\n"
	got := signPlaylist(playlist, "a.b+c")

	want := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10.0,\nplaylist0.ts?media_token=a.b%2Bc\n#EXTINF:10.0,\nplaylist1.ts?x=1&media_token=a.b%2Bc\n\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "#EXTM3U?") {
		t.Fatal("tag lines must not be signed")
	}
}

func TestServeSegmentRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MEDIA_ROOT", root)

	tempDir := filepath.Join(root, "temp", "episode-1-a1")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "playlist0.ts"), []byte("segment"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}

	h := NewHandler(nil)
	tests := []struct {
		name      string
		mediaType string
		id        string
		variant   string
		file      string
		status    int
	}{
		{"valid", "episode", "1", "a1", "playlist0.ts", http.StatusOK},
		{"dot dot", "episode", "1", "a1", "..", http.StatusBadRequest},
		{"parent file", "episode", "1", "a1", "../../secret.txt", http.StatusBadRequest},
		{"backslash", "episode", "1", "a1", `..\..\secret.txt`, http.StatusBadRequest},
		{"id traversal", "episode", `1\..\..`, "a1", "secret.txt", http.StatusBadRequest},
		{"bad type", "../temp", "1", "a1", "playlist0.ts", http.StatusBadRequest},
		{"variant traversal", "episode", "1", "..", "playlist0.ts", http.StatusBadRequest},
		{"variant not a track", "episode", "1", "x1", "playlist0.ts", http.StatusBadRequest},
		{"internal file", "episode", "1", "a1", "stream.json", http.StatusBadRequest},
		{"ffmpeg log", "episode", "1", "a1", "transcode.log", http.StatusBadRequest},
		{"ffmpeg playlist", "episode", "1", "a1", "ffmpeg.m3u8", http.StatusBadRequest},
		{"half written subtitle", "episode", "1", "a1", "subs_3.ass.tmp", http.StatusBadRequest},
		{"subtitle file (subtitles are burned in)", "episode", "1", "a1", "subs_3.vtt", http.StatusBadRequest},
		{"burned in picture", "episode", "1", "v-b4", "playlist9.ts", http.StatusNotFound},
		{"old combined variant", "episode", "1", "a1-b4", "playlist9.ts", http.StatusBadRequest},
		{"master of an audio track", "episode", "1", "a1", "master.m3u8", http.StatusBadRequest},
		{"master without a transcode", "episode", "1", "v", "master.m3u8", http.StatusNotFound},
		{"unwritten segment without a transcode", "episode", "1", "a1", "playlist5.ts", http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("type", tt.mediaType)
			rctx.URLParams.Add("id", tt.id)
			rctx.URLParams.Add("variant", tt.variant)
			rctx.URLParams.Add("file", tt.file)
			req := httptest.NewRequest(http.MethodGet, "/segment", nil)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

			rec := httptest.NewRecorder()
			h.ServeSegment(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if strings.Contains(rec.Body.String(), "secret") && !strings.Contains(rec.Body.String(), "invalid") {
				t.Fatal("served a file outside the temp dir")
			}
			// a text type here makes the proxy compress every segment
			if tt.status == http.StatusOK && rec.Header().Get("Content-Type") != "video/mp2t" {
				t.Fatalf("Content-Type = %q, want video/mp2t", rec.Header().Get("Content-Type"))
			}
		})
	}
}

func TestNativeTokenTTL(t *testing.T) {
	for _, tt := range []struct {
		duration float64
		want     time.Duration
	}{
		{24 * 60, auth.MediaTokenTTL + 24*time.Minute},
		{3 * 3600, 5 * time.Hour},
		// never shorter than a reminting player's, never longer than the cap
		{0, auth.MediaTokenTTL},
		{12 * 3600, maxNativeTokenTTL},
	} {
		if got := nativeTokenTTL(tt.duration); got != tt.want {
			t.Errorf("nativeTokenTTL(%v) = %v, want %v", tt.duration, got, tt.want)
		}
	}
}

// the picture with each audio track as a rendition, the chosen one first to play, every URL signed
func TestMasterPlaylist(t *testing.T) {
	manifest := streamManifest{Width: 3840, Height: 2160, Audio: []audioTrack{
		{Index: 1, Language: "jpn", Label: "Japanese"},
		{Index: 2, Language: "eng", Label: "English"},
		{Index: 3, Language: "eng", Label: "English"},
		{Index: 4, Language: "und", Label: `Say "hi"`},
	}}
	got := masterPlaylist(manifest, 2, "?t=abc")
	for _, want := range []string{
		`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Japanese",LANGUAGE="jpn",DEFAULT=NO,AUTOSELECT=NO,URI="../a1/playlist.m3u8?t=abc"`,
		`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="English",LANGUAGE="eng",DEFAULT=YES,AUTOSELECT=YES,URI="../a2/playlist.m3u8?t=abc"`,
		// names differ within the group
		`NAME="English (2)",LANGUAGE="eng",DEFAULT=NO`,
		// no language when it's unknown, and no quote breaking the attribute
		`NAME="Say 'hi'",DEFAULT=NO`,
		`#EXT-X-STREAM-INF:BANDWIDTH=8400000,CODECS="avc1.64002a,mp4a.40.2",RESOLUTION=1920x1080,AUDIO="audio"` + "\nplaylist.m3u8?t=abc\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("master missing %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "DEFAULT=YES") != 1 {
		t.Errorf("not exactly one default:\n%s", got)
	}
	// or Safari picks another by the device's language
	if strings.Count(got, "AUTOSELECT=YES") != 1 {
		t.Errorf("not only the chosen track is auto-selectable:\n%s", got)
	}

	// an audio track that isn't there: the first plays
	if got := masterPlaylist(manifest, 9, ""); !strings.Contains(got, `NAME="Japanese",LANGUAGE="jpn",DEFAULT=YES,AUTOSELECT=YES`) ||
		strings.Count(got, "AUTOSELECT=YES") != 1 {
		t.Errorf("the first track isn't the default:\n%s", got)
	}

	// a video without audio has no group
	silent := masterPlaylist(streamManifest{}, -1, "?t=x")
	if strings.Contains(silent, "AUDIO") || strings.Contains(silent, "mp4a") {
		t.Errorf("a silent video lists audio:\n%s", silent)
	}
}

func TestRenditionNames(t *testing.T) {
	got := renditionNames([]audioTrack{
		{Index: 1, Label: "Japanese"}, {Index: 2, Label: "English"}, {Index: 3, Label: "English"},
		{Index: 4, Label: `The "Cut"`}, {Index: 5},
	})
	want := []string{"Japanese", "English", "English (2)", "The 'Cut'", "Track 5"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
