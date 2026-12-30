package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Silo-Server/silo-server/internal/ai/jobrunner"
	"github.com/Silo-Server/silo-server/internal/ai/llm"
	aitranslate "github.com/Silo-Server/silo-server/internal/ai/translate"
	"github.com/Silo-Server/silo-server/internal/ai/usage"
)

// LLMTranslator translates subtitle cues with an OpenAI-compatible chat model
// via the shared aitranslate batch protocol. Only the text is sent to the
// model — timestamps never leave the server — so timing alignment is
// structurally guaranteed. A few preceding source cues are included as
// untranslated context so the model can keep scene continuity across batch
// boundaries.
type LLMTranslator struct {
	client *llm.Client
	// batching is atomic so admin settings changes apply to jobs started
	// afterwards without rebuilding the translator.
	batchSize        atomic.Int32
	contextNeighbors atomic.Int32
	// thinkingRejected is set once the provider refuses the low reasoning
	// effort withoutThinking sends.
	thinkingRejected atomic.Bool
}

// NewLLMTranslator builds a translator. batchSize and contextNeighbors fall
// back to sane defaults when non-positive.
func NewLLMTranslator(client *llm.Client, batchSize, contextNeighbors int) *LLMTranslator {
	t := &LLMTranslator{client: client}
	t.SetBatching(batchSize, contextNeighbors)
	return t
}

// SetBatching updates the translation batch size and context-neighbor count.
// Safe for concurrent use; jobs started afterwards pick the new values up.
// Non-positive batch sizes and negative neighbor counts fall back to the
// same defaults as construction.
func (t *LLMTranslator) SetBatching(batchSize, contextNeighbors int) {
	if batchSize <= 0 {
		batchSize = 40
	}
	if contextNeighbors < 0 {
		contextNeighbors = 0
	}
	t.batchSize.Store(int32(batchSize))
	t.contextNeighbors.Store(int32(contextNeighbors))
}

// Translate implements Translator.
func (t *LLMTranslator) Translate(ctx context.Context, req TranslateRequest, onBatch func(batch []SubtitleCue, done, total int)) ([]SubtitleCue, error) {
	if t.client == nil {
		return nil, fmt.Errorf("translator client is nil")
	}
	if strings.TrimSpace(req.TargetLanguage) == "" {
		return nil, fmt.Errorf("target language is required")
	}
	total := len(req.Cues)
	if total == 0 {
		return nil, fmt.Errorf("no cues to translate")
	}

	// Preserve timing by copying input cues and only replacing Lines.
	out := make([]SubtitleCue, total)
	copy(out, req.Cues)

	segments := make([]aitranslate.Segment, total)
	for i, c := range req.Cues {
		segments[i] = aitranslate.Segment{ID: strconv.Itoa(i + 1), Text: strings.Join(c.Lines, "\n")}
	}

	srcName := aitranslate.LanguageDisplayName(req.SourceLanguage)
	tgtName := aitranslate.LanguageDisplayName(req.TargetLanguage)

	ctx = t.withoutThinking(ctx)
	// Between two provider calls the job hands its AI slot to jobs queued
	// behind it, so a long translation cannot hold the shared bound for its
	// whole length. Yield only acts inside a dispatched job.
	calls := 0
	chat := func(ctx context.Context, system, user string) (string, error) {
		if calls > 0 {
			if err := jobrunner.Yield(ctx); err != nil {
				return "", err
			}
		}
		calls++
		messages := []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		}
		chatCtx := usage.WithFeature(ctx, usage.FeatureSubtitleTranslation)
		content, err := t.client.Chat(chatCtx, messages, true)
		if err != nil && t.thinkingOffRejected(ctx, err) {
			// The provider refused reasoning_effort "none": ask again with
			// the configured effort and stop sending it.
			content, err = t.client.Chat(llm.WithTextConfig(chatCtx, t.configured(ctx)), messages, true)
		}
		if err != nil {
			return "", &providerError{err: err}
		}
		return content, nil
	}

	translated, err := aitranslate.Translate(ctx, chat, aitranslate.Request{
		Segments:         segments,
		SystemPrompt:     translationSystemPrompt(srcName, tgtName),
		TargetName:       tgtName,
		EntryNoun:        "cues",
		BatchSize:        int(t.batchSize.Load()),
		ContextNeighbors: int(t.contextNeighbors.Load()),
		// DavyFlix: the first batch reaches the player after one round trip,
		// the rest of the file translates several batches at a time.
		Concurrency: translateConcurrency,
	}, func(batch []aitranslate.Segment, done, totalSegs int) {
		// Batches are contiguous ranges but may finish out of order; segment
		// IDs are 1-based positions.
		start, err := strconv.Atoi(batch[0].ID)
		if err != nil {
			return
		}
		start--
		end := start + len(batch)
		for i, seg := range batch {
			out[start+i].Lines = splitCueLines(seg.Text)
		}
		if onBatch != nil {
			onBatch(out[start:end], done, totalSegs)
		}
	})
	if err != nil {
		return nil, err
	}

	// Map the full result too: covers callers without an onBatch callback.
	for i, seg := range translated {
		out[i].Lines = splitCueLines(seg.Text)
	}
	return out, nil
}

func translationSystemPrompt(srcName, tgtName string) string {
	src := srcName
	if src == "" {
		src = "the source language"
	}
	return fmt.Sprintf(
		"You are a professional subtitle translator. Translate subtitle cues from %s into %s. "+
			"Produce natural, idiomatic %s that preserves meaning, tone, register, and proper nouns. "+
			"You receive a JSON object whose keys are cue numbers and whose values are the source text. "+
			"Respond with ONLY a JSON object using the exact same keys, where each value is the translation of that cue. "+
			"Preserve line breaks within a cue as \\n. Do not add, remove, merge, split, reorder, or renumber cues, "+
			"and do not output anything except the JSON object.",
		src, tgtName, tgtName,
	)
}

func splitCueLines(v string) []string {
	lines := strings.Split(v, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// translateConcurrency is how many translation batches run at once after the
// first one (DavyFlix).
const translateConcurrency = 4

type configuredTextKey struct{}

// fastReasoningEffort is the lowest thinking level a Gemini Flash model takes
// on the OpenAI-compatible endpoint: "none" (thinking budget 0) on 2.x,
// "minimal" on 3.x, which cannot switch thinking off. Other models keep the
// configured effort.
func fastReasoningEffort(model string) string {
	model = strings.ToLower(model)
	if !strings.Contains(model, "gemini") || !strings.Contains(model, "flash") {
		return ""
	}
	if strings.Contains(model, "gemini-2") {
		return "none"
	}
	return "minimal"
}

// withoutThinking binds a text config with thinking off for subtitle
// translation (DavyFlix): a subtitle line needs no reasoning, and thinking
// adds seconds to every batch.
func (t *LLMTranslator) withoutThinking(ctx context.Context) context.Context {
	if t.thinkingRejected.Load() {
		return ctx
	}
	cfg, err := t.client.TextConfig(ctx)
	if err != nil {
		return ctx
	}
	effort := fastReasoningEffort(cfg.ChatModel)
	if effort == "" || cfg.ReasoningEffort == effort {
		return ctx
	}
	ctx = context.WithValue(ctx, configuredTextKey{}, cfg)
	fast := cfg
	fast.ReasoningEffort = effort
	return llm.WithTextConfig(ctx, fast)
}

func (t *LLMTranslator) configured(ctx context.Context) llm.Config {
	cfg, _ := ctx.Value(configuredTextKey{}).(llm.Config)
	return cfg
}

// thinkingOffRejected reports a 400 on a request withoutThinking changed, and
// stops changing later requests.
func (t *LLMTranslator) thinkingOffRejected(ctx context.Context, err error) bool {
	if _, ok := ctx.Value(configuredTextKey{}).(llm.Config); !ok {
		return false
	}
	httpErr, ok := errors.AsType[*llm.HTTPError](err)
	if !ok || httpErr.StatusCode != http.StatusBadRequest || httpErr.InResponse {
		return false
	}
	t.thinkingRejected.Store(true)
	return true
}
