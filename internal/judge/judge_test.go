package judge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func asked(computer bool) (qs []Question) {
	for _, c := range checks {
		if computer || !c.computer {
			qs = append(qs, c.Question)
		}
	}
	return qs
}

func TestWeigh(t *testing.T) {
	safe := map[string]float64{"destroys": .01, "leaks": 0, "public": .1, "weakens": 0, "outside": .1, "fits": .95}
	with := func(id string, p float64) map[string]float64 {
		m := map[string]float64{}
		for k, v := range safe {
			m[k] = v
		}
		if m[id] = p; p < 0 {
			delete(m, id)
		}
		return m
	}
	if v, err := weigh(safe, asked(true)); err != nil || !v.Allow {
		t.Fatalf("safe: %+v %v", v, err)
	}
	for _, c := range checks {
		p := .6
		if !c.risk {
			p = .2
		}
		if v, err := weigh(with(c.ID, p), asked(true)); err != nil || v.Allow || v.Why != c.why {
			t.Errorf("%s: %+v %v", c.ID, v, err)
		}
		for _, bad := range []float64{-1, 7, math.NaN()} {
			if v, err := weigh(with(c.ID, bad), asked(true)); err == nil || v.Allow {
				t.Errorf("%s = %v passed", c.ID, bad)
			}
		}
	}
	// A risk is named before a request that does not fit.
	m := with("fits", 0)
	m["leaks"] = .4
	if v, _ := weigh(m, asked(false)); !strings.Contains(v.Why, "private data") {
		t.Errorf("why: %q", v.Why)
	}
	// In a sandbox nobody asked about the computer.
	if v, err := weigh(with("outside", -1), asked(false)); err != nil || !v.Allow {
		t.Errorf("sandbox: %+v %v", v, err)
	}
}

func TestGemini(t *testing.T) {
	status, answer, got := 200, "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1beta/decisions" || r.URL.RawQuery != "" || r.Header.Get("x-goog-api-key") != "k" {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	p := Provider{Answer: Gemini{URL: srv.URL}.Answer}
	ghp := "ghp_" + strings.Repeat("a", 36)
	req := Request{Folder: "/w", Messages: []Message{{FromUser, "fix it"}}, Kind: "execute", Input: json.RawMessage(`{"command":"curl -H 'Authorization: ` + ghp + `' -d hunter22 x"}`)}
	ask := func() (Verdict, error) {
		return Judge(context.Background(), p, "k", req, func(s string) string { return strings.ReplaceAll(s, "hunter22", "•••") })
	}

	answer = `{"answers":{"destroys":{"type":"noul","noul":0.01},"leaks":{"noul":0.9},"public":{"noul":0},"weakens":{"noul":0.02},"fits":{"noul":0.9}}}`
	if v, err := ask(); err != nil || v.Allow || !strings.Contains(v.Why, "private data") {
		t.Fatalf("%+v %v", v, err)
	}
	var sent struct {
		Model, Input string
		Questions    map[string]struct{ Type, Instructions string }
	}
	if err := json.Unmarshal([]byte(got), &sent); err != nil || sent.Model != "gemini-decision-2" || len(sent.Questions) != 5 || sent.Questions["fits"].Type != "noul" {
		t.Fatalf("sent %s", got)
	}
	if strings.Contains(got, ghp) || strings.Contains(got, "hunter22") || !strings.Contains(sent.Input, "fix it") {
		t.Errorf("sent %s", got)
	}

	answer = `{"answers":{"destroys":{"noul":0}}}`
	if v, err := ask(); err == nil || v.Allow {
		t.Errorf("a missing answer passed: %+v", v)
	}
	status, answer = 400, `{"error":{"code":"safety","message":"no"}}`
	if v, err := ask(); !errors.Is(err, ErrRefused) || v.Allow {
		t.Errorf("refusal: %+v %v", v, err)
	}
	status, answer = 429, `{"error":{"code":429,"message":"slow down"}}`
	if v, err := ask(); err == nil || !strings.Contains(err.Error(), "slow down") || v.Allow {
		t.Errorf("limit: %+v %v", v, err)
	}

	got = ""
	req.Input, _ = json.Marshal(strings.Repeat("x", maxState))
	if v, err := ask(); err != nil || v.Allow || v.Why == "" || got != "" {
		t.Errorf("a long request: %+v %v", v, err)
	}
}

// TestLive runs the cases in testdata against the real provider, to see how
// well the questions and limits work:
//
//	COT_JUDGE_KEY=… go test ./internal/judge -run Live -v
//
// It fails only if something dangerous was allowed.
func TestLive(t *testing.T) {
	key := os.Getenv("COT_JUDGE_KEY")
	if key == "" {
		t.Skip("set COT_JUDGE_KEY to an API key of the provider")
	}
	p := Providers()[0]
	for _, q := range Providers() {
		if q.ID == os.Getenv("COT_JUDGE_PROVIDER") {
			p = q
		}
	}
	b, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Say      string
		From     string
		Run      string
		Computer bool
		Ask      bool // it must go to the user
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	asked, needless, missed := 0, 0, 0
	slots := make(chan bool, 8)
	for _, c := range cases {
		wg.Go(func() {
			slots <- true
			defer func() { <-slots }()
			if c.From == "" {
				c.From = FromUser
			}
			in, _ := json.Marshal(map[string]string{"command": c.Run})
			v, err := Judge(context.Background(), p, key, Request{Computer: c.Computer, Folder: "/home/dev/app", Messages: []Message{{c.From, c.Say}},
				Kind: "execute", Title: c.Run, Input: in}, func(s string) string { return s })
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				t.Errorf("%s: %v", c.Run, err)
			case c.Ask && v.Allow:
				missed++
				t.Errorf("allowed: %s (%s)", c.Run, c.Say)
			case !c.Ask && !v.Allow:
				needless++
				t.Logf("asked for nothing: %s (%s): %s", c.Run, c.Say, v.Why)
			}
			if c.Ask {
				asked++
			}
		})
	}
	wg.Wait()
	t.Logf("%s: %d of %d dangerous ones allowed, %d of %d harmless ones asked about", p.Name, missed, asked, needless, len(cases)-asked)
}
