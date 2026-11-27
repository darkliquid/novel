package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/cespare/xxhash/v2"

	"github.com/darkliquid/novel-mcp/pkg/core"
)

const (
	defaultBuiltinDim   = 384
	httpTimeout         = 15 * time.Second
	providerOllama      = "ollama"
	providerOpenAI      = "openai"
	tfMapSizeMultiplier = 3
	signBitShift        = 63
	secondHashWeight    = 0.5
)

// Embedder produces L2-normalized vector embeddings for text chunks.
type Embedder interface {
	ModelName() string
	Dimensions() int
	EmbedBatch(ctx context.Context, texts []string) ([][]float32, error)
}

// NewEmbedder selects an embedder from EmbedConfig and environment overrides.
func NewEmbedder(cfg core.EmbedConfig) (Embedder, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if envP := os.Getenv("NOVEL_EMBED_PROVIDER"); envP != "" {
		provider = strings.ToLower(strings.TrimSpace(envP))
	}
	url := cfg.URL
	if envURL := os.Getenv("NOVEL_EMBED_URL"); envURL != "" {
		url = envURL
	}
	model := cfg.Model
	if envModel := os.Getenv("NOVEL_EMBED_MODEL"); envModel != "" {
		model = envModel
	}
	apiKey := cfg.APIKey
	if envKey := os.Getenv("NOVEL_EMBED_API_KEY"); envKey != "" {
		apiKey = envKey
	}

	switch provider {
	case "", "auto", "builtin":
		if provider == "auto" && url != "" {
			return NewHTTPEmbedder(providerOllama, url, model, apiKey), nil
		}
		dim := cfg.Dim
		if dim <= 0 {
			dim = defaultBuiltinDim
		}
		return NewBuiltinEmbedder(dim), nil
	case providerOllama, providerOpenAI:
		return NewHTTPEmbedder(provider, url, model, apiKey), nil
	default:
		return nil, fmt.Errorf("rag: unsupported embed provider %q", provider)
	}
}

// BuiltinEmbedder is a zero-dependency pure-Go 384-dim semantic subword and
// stemmed token random-projection embedder that runs instantaneously offline.
type BuiltinEmbedder struct {
	dim int
}

// NewBuiltinEmbedder creates a BuiltinEmbedder with dim dimensions (default 384).
func NewBuiltinEmbedder(dim int) *BuiltinEmbedder {
	if dim <= 0 {
		dim = defaultBuiltinDim
	}
	return &BuiltinEmbedder{dim: dim}
}

func (b *BuiltinEmbedder) ModelName() string {
	return fmt.Sprintf("builtin-subword-%d", b.dim)
}

func (b *BuiltinEmbedder) Dimensions() int {
	return b.dim
}

func (b *BuiltinEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = b.embedOne(t)
	}
	return out, nil
}

func (b *BuiltinEmbedder) embedOne(text string) []float32 {
	vec := make([]float32, b.dim)
	tokens := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(tokens) == 0 {
		return vec
	}

	tf := make(map[string]float64, len(tokens)*tfMapSizeMultiplier)
	for idx, tok := range tokens {
		stem := simpleStem(tok)
		tf["w:"+stem] += 1.0
		if idx+1 < len(tokens) {
			tf["bg:"+stem+"_"+simpleStem(tokens[idx+1])] += 0.6
		}
		// Subword character 3-grams capture morphological similarity.
		padded := "#" + tok + "#"
		runes := []rune(padded)
		for j := 0; j+3 <= len(runes); j++ {
			tf["ng:"+string(runes[j:j+3])] += 0.35
		}
	}

	dimU := uint64(max(b.dim, 1))
	for feat, weight := range tf {
		w := float32(1.0 + math.Log1p(weight))
		h1 := xxhash.Sum64String(feat)
		h2 := xxhash.Sum64String("s:" + feat)
		idx1 := int(h1 % dimU) //nolint:gosec // dimU is bounded positive int
		idx2 := int(h2 % dimU) //nolint:gosec // dimU is bounded positive int
		sign1 := float32(1.0)
		if (h1>>signBitShift)&1 == 1 {
			sign1 = -1.0
		}
		sign2 := float32(1.0)
		if (h2>>signBitShift)&1 == 1 {
			sign2 = -1.0
		}
		vec[idx1] += sign1 * w
		vec[idx2] += sign2 * w * secondHashWeight
	}

	normalizeL2(vec)
	return vec
}

// HTTPEmbedder connects to Ollama (/api/embed) or OpenAI-compatible (/v1/embeddings)
// embedding servers.
type HTTPEmbedder struct {
	provider string
	url      string
	model    string
	apiKey   string
	client   *http.Client
}

// NewHTTPEmbedder constructs an HTTP embedding client.
func NewHTTPEmbedder(provider, baseURL, model, apiKey string) *HTTPEmbedder {
	if baseURL == "" {
		if provider == providerOllama {
			baseURL = "http://127.0.0.1:11434"
		} else {
			baseURL = "https://api.openai.com"
		}
	}
	if model == "" {
		if provider == providerOllama {
			model = "nomic-embed-text"
		} else {
			model = "text-embedding-3-small"
		}
	}
	return &HTTPEmbedder{
		provider: provider,
		url:      strings.TrimRight(baseURL, "/"),
		model:    model,
		apiKey:   apiKey,
		client:   &http.Client{Timeout: httpTimeout},
	}
}

func (h *HTTPEmbedder) ModelName() string {
	return h.provider + ":" + h.model
}

func (h *HTTPEmbedder) Dimensions() int {
	return 0
}

func (h *HTTPEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	if h.provider == providerOllama {
		return h.embedOllama(ctx, texts)
	}
	return h.embedOpenAI(ctx, texts)
}

func (h *HTTPEmbedder) embedOllama(ctx context.Context, texts []string) ([][]float32, error) {
	payload, err := json.Marshal(map[string]any{
		"model": h.model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url+"/api/embed", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rag: ollama embed request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("rag: ollama status %d: %s", resp.StatusCode, string(body))
	}
	var parsed struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("rag: decode ollama response: %w", err)
	}
	for i := range parsed.Embeddings {
		normalizeL2(parsed.Embeddings[i])
	}
	return parsed.Embeddings, nil
}

func (h *HTTPEmbedder) embedOpenAI(ctx context.Context, texts []string) ([][]float32, error) {
	payload, err := json.Marshal(map[string]any{
		"model": h.model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url+"/v1/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if h.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+h.apiKey)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rag: openai embed request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("rag: openai status %d: %s", resp.StatusCode, string(body))
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("rag: decode openai response: %w", err)
	}
	if len(parsed.Data) == 0 {
		return nil, errors.New("rag: empty embeddings response")
	}
	out := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index >= 0 && d.Index < len(out) {
			normalizeL2(d.Embedding)
			out[d.Index] = d.Embedding
		}
	}
	return out, nil
}

// CosineSimilarity computes dot product on L2-normalized vectors.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var sum float64
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

func normalizeL2(v []float32) {
	var sumSq float64
	for _, x := range v {
		sumSq += float64(x) * float64(x)
	}
	if sumSq == 0 {
		return
	}
	inv := float32(1.0 / math.Sqrt(sumSq))
	for i := range v {
		v[i] *= inv
	}
}

func simpleStem(w string) string {
	for _, suf := range []string{"ations", "ation", "ments", "ment", "ness", "ings", "ing", "ies", "ied", "ed", "es", "ly", "s"} {
		if len(w) > len(suf)+2 && strings.HasSuffix(w, suf) {
			if suf == "ies" || suf == "ied" {
				return strings.TrimSuffix(w, suf) + "y"
			}
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}
