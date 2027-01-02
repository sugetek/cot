package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
)

// Gemini asks Google's decision model (https://aistudio.google.com/docs/decisions).
type Gemini struct {
	URL  string // default GeminiURL
	HTTP *http.Client
}

// GeminiURL is where the API is. Only the end-to-end tests change it.
var GeminiURL = "https://generativelanguage.googleapis.com"

// geminiRefusals are the codes of its safety filters.
var geminiRefusals = []string{"safety", "prohibited_content", "blocklist", "image_safety", "content_blocked"}

// Answer implements Provider.
func (g Gemini) Answer(ctx context.Context, key, state string, qs []Question) (map[string]float64, error) {
	type question struct {
		Type         string `json:"type"`
		Instructions string `json:"instructions"`
	}
	body := struct {
		Model     string              `json:"model"`
		Input     string              `json:"input"`
		Questions map[string]question `json:"questions"`
	}{"gemini-decision-2", state, map[string]question{}}
	for _, q := range qs {
		body.Questions[q.ID] = question{"noul", q.Ask}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := g.URL
	if url == "" {
		url = GeminiURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/v1beta/decisions", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", key) // not in the URL, which ends up in logs
	hc := g.HTTP
	if hc == nil {
		// Go would pass the key on to where a redirect leads.
		hc = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Error struct {
			Code    any    `json:"code"` // a word, or a number as in Google's other APIs
			Message string `json:"message"`
		} `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	if res.StatusCode != http.StatusOK {
		if code, _ := out.Error.Code.(string); slices.Contains(geminiRefusals, code) {
			return nil, ErrRefused
		}
		return nil, fmt.Errorf("Gemini answered %d: %s", res.StatusCode, out.Error.Message)
	}
	if err != nil {
		return nil, fmt.Errorf("read Gemini's answer: %w", err)
	}
	answers := map[string]float64{}
	for id, a := range out.Answers {
		if a.Noul != nil {
			answers[id] = *a.Noul
		}
	}
	return answers, nil
}
