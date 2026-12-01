package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Silo-Server/silo-server/internal/ai/llm"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// dutch is the fake Gemini's phrasebook: English cue text to its Dutch translation.
var dutch = map[string]string{
	"Good morning, Mom.":      "Goedemorgen, mam.",
	"The coffee is ready.":    "De koffie is klaar.",
	"See you at the station.": "Tot straks op het bureau.",
}

// fakeGemini answers OpenAI-compatible chat completions the way Gemini's
// /v1beta/openai endpoint does, translating each indexed cue with the phrasebook.
type fakeGemini struct {
	mu    sync.Mutex
	paths []string
	auth  []string
	model []string
}

func (g *fakeGemini) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model    string `json:"model"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	g.mu.Lock()
	g.paths = append(g.paths, r.URL.Path)
	g.auth = append(g.auth, r.Header.Get("Authorization"))
	g.model = append(g.model, req.Model)
	g.mu.Unlock()

	user := req.Messages[len(req.Messages)-1].Content
	start := strings.LastIndex(user, `{"1":`)
	end := strings.LastIndex(user, "}")
	var batch map[string]string
	if start < 0 || end < start || json.Unmarshal([]byte(user[start:end+1]), &batch) != nil {
		http.Error(w, "no cue batch", http.StatusBadRequest)
		return
	}
	out := make(map[string]string, len(batch))
	for key, text := range batch {
		nl, ok := dutch[text]
		if !ok {
			nl = "[onvertaald] " + text
		}
		out[key] = nl
	}
	content, _ := json.Marshal(out)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": string(content)}}},
	})
}

// fakeWhisper answers /v1/audio/transcriptions with English verbose_json segments.
type fakeWhisper struct {
	mu    sync.Mutex
	calls int
	auth  string
}

func (f *fakeWhisper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/audio/transcriptions" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing audio", http.StatusBadRequest)
		return
	}
	audio, _ := io.ReadAll(file)
	if len(audio) < 44 || string(audio[:4]) != "RIFF" {
		http.Error(w, "audio is not WAV", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.calls++
	f.auth = r.Header.Get("Authorization")
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"language": "english",
		"text":     "Good morning, Mom. The coffee is ready. See you at the station.",
		"segments": []map[string]any{
			{"start": 0.0, "end": 1.0, "text": " Good morning, Mom."},
			{"start": 1.0, "end": 2.0, "text": " The coffee is ready."},
			{"start": 2.0, "end": 3.0, "text": " See you at the station."},
		},
	})
}

func newDutchTestClient(t *testing.T) (*llm.Client, *fakeGemini, *fakeWhisper) {
	t.Helper()
	gemini, whisper := &fakeGemini{}, &fakeWhisper{}
	geminiSrv, whisperSrv := httptest.NewServer(gemini), httptest.NewServer(whisper)
	t.Cleanup(geminiSrv.Close)
	t.Cleanup(whisperSrv.Close)
	client := llm.NewClient(llm.Config{
		// The Gemini provider's chat endpoint, as config.AIProviderTypes builds it.
		BaseURL:    geminiSrv.URL + "/v1beta/openai",
		APIKey:     "gemini-key",
		ChatModel:  "gemini-flash",
		ASRBaseURL: whisperSrv.URL,
		ASRAPIKey:  "whisper-key",
		ASRModel:   "whisper-1",
	})
	return client, gemini, whisper
}

// Gemini translates English subtitle cues to Dutch through its
// OpenAI-compatible endpoint, keeping every cue's timing.
func TestLLMTranslatorTranslatesToDutchViaGemini(t *testing.T) {
	client, gemini, _ := newDutchTestClient(t)
	translator := NewLLMTranslator(client, 40, 2)
	in := []SubtitleCue{testCue(0, "Good morning, Mom."), testCue(5, "The coffee is ready.")}

	out, err := translator.Translate(context.Background(), TranslateRequest{
		Cues: in, SourceLanguage: "en", TargetLanguage: "nl",
	}, nil)
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	want := []string{"Goedemorgen, mam.", "De koffie is klaar."}
	for i, cue := range out {
		if got := strings.Join(cue.Lines, "\n"); got != want[i] || cue.Start != in[i].Start || cue.End != in[i].End {
			t.Fatalf("cue %d = %q %v-%v, want %q %v-%v", i, got, cue.Start, cue.End, want[i], in[i].Start, in[i].End)
		}
	}
	if len(gemini.paths) == 0 || gemini.paths[0] != "/v1beta/openai/chat/completions" ||
		gemini.auth[0] != "Bearer gemini-key" || gemini.model[0] != "gemini-flash" {
		t.Fatalf("Gemini request = %v %v %v", gemini.paths, gemini.auth, gemini.model)
	}
}

// One Dutch AI job on an English film streamed over HTTP: ffmpeg extracts the audio, Whisper
// transcribes it, Gemini translates the transcript, and the stored track is a
// Dutch WebVTT the player can load.
func TestTranscribeTranslateProducesDutchVTT(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	media := filepath.Join(t.TempDir(), "film.mkv")
	gen := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:a", "aac", "-metadata:s:a:0", "language=eng", media)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("create test film: %v\n%s", err, out)
	}

	// Serve the film over HTTP, the way a virtual stream reaches ffmpeg
	// through the relay, so extraction streams it instead of reading a file.
	filmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, media)
	}))
	defer filmSrv.Close()

	client, gemini, whisper := newDutchTestClient(t)
	cfg := Config{
		Configured: true, SpeechConfigured: true, TranslateEnabled: true, TranscribeEnabled: true,
		ChatModel: "gemini-flash", ASRModel: "whisper-1", BatchSize: 40, ContextNeighbors: 2,
	}
	repo, store := &recordingRepo{}, &recordingSubtitleStore{}
	file := &models.MediaFile{ID: 10, FilePath: filmSrv.URL + "/film.mkv", Duration: 3, AudioTracks: []models.AudioTrack{{Language: "eng", Default: true}}}
	svc := newRunTranscribeServiceWithFile(repo, NewLLMTranslator(client, cfg.BatchSize, cfg.ContextNeighbors),
		NewWhisperTranscriber(client, ffmpeg, 600), store, nil, cfg, file)
	if !svc.Enabled(context.Background()) || !svc.TranscribeEnabled() {
		t.Fatalf("status reports translate=%v transcribe=%v, want both on", svc.Enabled(context.Background()), svc.TranscribeEnabled())
	}

	svc.runTranscribe(context.Background(), &Job{
		ID: 1, MediaFileID: 10, Kind: JobKindTranscribeTranslate, SourceIndex: -1, TargetLanguage: "nl",
	})

	if len(repo.failures) > 0 {
		t.Fatalf("job failed: %#v", repo.failures)
	}
	if whisper.calls == 0 || whisper.auth != "Bearer whisper-key" || len(gemini.paths) == 0 {
		t.Fatalf("whisper calls %d auth %q, gemini calls %d", whisper.calls, whisper.auth, len(gemini.paths))
	}
	var nl *string
	for i := range store.stored {
		if store.stored[i].Language != "nl" {
			continue
		}
		// The track is stored as SRT; the player receives it through the same
		// WebVTT conversion the subtitle endpoint applies.
		vtt, err := playback.ConvertToVTT(store.stored[i].Data, string(store.stored[i].Format))
		if err != nil {
			t.Fatalf("convert Dutch %s track to VTT: %v", store.stored[i].Format, err)
		}
		data := string(vtt)
		nl = &data
	}
	if nl == nil {
		t.Fatalf("no Dutch track stored: %#v", store.stored)
	}
	for _, want := range []string{"WEBVTT", "-->", "Goedemorgen, mam.", "De koffie is klaar.", "Tot straks op het bureau."} {
		if !strings.Contains(*nl, want) {
			t.Fatalf("Dutch VTT lacks %q:\n%s", want, *nl)
		}
	}
	if strings.Contains(*nl, "onvertaald") {
		t.Fatalf("Dutch VTT has untranslated cues:\n%s", *nl)
	}
}
