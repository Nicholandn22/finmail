// Package ai enriches emails with LLM analysis (category, summary,
// direction) via the Google Gemini API.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	endpoint = "https://generativelanguage.googleapis.com/v1beta/models"

	// maxBodyRunes keeps prompts small and cheap; the useful signal sits
	// at the top of notification emails anyway.
	maxBodyRunes = 6000
)

// Categories the model must choose from; enforced again in parseAnalysis
// so a hallucinated value can never reach the database.
var categories = []string{
	"makanan", "transportasi", "belanja", "tagihan", "transfer",
	"hiburan", "kesehatan", "pendidikan", "gaji", "investasi", "lainnya",
}

type Analysis struct {
	Category  string `json:"kategori"`
	Summary   string `json:"ringkasan"`
	Direction string `json:"arah"`
}

type Gemini struct {
	apiKey string
	model  string
	client *http.Client
}

func NewGemini(apiKey, model string) *Gemini {
	return &Gemini{
		apiKey: apiKey,
		model:  model,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (g *Gemini) Analyze(ctx context.Context, subject, body string) (*Analysis, error) {
	if runes := []rune(body); len(runes) > maxBodyRunes {
		body = string(runes[:maxBodyRunes])
	}

	prompt := fmt.Sprintf(`Kamu menganalisis email yang masuk ke inbox pemilik akun.
Balas HANYA dengan JSON sesuai skema.
- "kategori": golongkan email ini ke salah satu dari: %s.
- "ringkasan": satu kalimat bahasa Indonesia yang merangkum isi email.
- "arah": "keluar" jika uang pemilik akun berkurang, "masuk" jika bertambah, "tidak_diketahui" jika bukan transaksi.

Subjek: %s

Isi email:
%s`, strings.Join(categories, ", "), subject, body)

	requestBody, err := json.Marshal(map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]string{{"text": prompt}}},
		},
		"generationConfig": map[string]any{
			"temperature":      0.2,
			"responseMimeType": "application/json",
			"responseSchema": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"kategori":  map[string]any{"type": "STRING", "enum": categories},
					"ringkasan": map[string]any{"type": "STRING"},
					"arah": map[string]any{
						"type": "STRING",
						"enum": []string{"keluar", "masuk", "tidak_diketahui"},
					},
				},
				"required": []string{"kategori", "ringkasan", "arah"},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode gemini request: %w", err)
	}

	url := fmt.Sprintf("%s/%s:generateContent", endpoint, g.model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(requestBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// The key travels in a header, never in the URL, so it cannot leak
	// into logs or error messages.
	req.Header.Set("x-goog-api-key", g.apiKey)

	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gemini request failed: %w", err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read gemini response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini responded %d: %s", resp.StatusCode, truncate(string(payload), 300))
	}

	var response struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(response.Candidates) == 0 || len(response.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("gemini returned no candidates")
	}
	return parseAnalysis(response.Candidates[0].Content.Parts[0].Text)
}

// parseAnalysis validates the model output before anyone trusts it.
func parseAnalysis(text string) (*Analysis, error) {
	var analysis Analysis
	if err := json.Unmarshal([]byte(text), &analysis); err != nil {
		return nil, fmt.Errorf("model returned invalid JSON: %w", err)
	}
	if !slices.Contains(categories, analysis.Category) {
		analysis.Category = "lainnya"
	}
	if analysis.Direction != "keluar" && analysis.Direction != "masuk" {
		analysis.Direction = ""
	}
	analysis.Summary = strings.TrimSpace(analysis.Summary)
	return &analysis, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
