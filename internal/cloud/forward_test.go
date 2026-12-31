package cloud

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// through serves a page that asks for everything through a Client of server.
func through(t *testing.T, server http.HandlerFunc) *httptest.Server {
	there := httptest.NewServer(server)
	t.Cleanup(there.Close)
	c := &Client{URL: there.URL, Cookie: "sealed"}
	here := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/terminal") {
			_ = c.ForwardSocket(w, r, r.URL.Path)
			return
		}
		_ = c.Forward(w, r, r.URL.Path, 10)
	}))
	t.Cleanup(here.Close)
	return here
}

func TestForwardPassesOnlyData(t *testing.T) {
	here := through(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Cot-Request") == "" || !strings.Contains(r.Header.Get("Cookie"), "sealed") || strings.Contains(r.Header.Get("Cookie"), "cot_local") || r.URL.Query().Has("dev_user") {
			t.Errorf("%s %s %v", r.Method, r.URL, r.Header)
		}
		http.SetCookie(w, &http.Cookie{Name: "cot_local", Value: "x"})
		w.Header().Set("Access-Control-Allow-Origin", "*")
		switch r.URL.Path {
		case "/api/v1/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"a":"`+r.URL.Query().Get("a")+`"}`)
		case "/api/v1/html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<script>")
		case "/api/v1/svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = io.WriteString(w, "<svg>")
		case "/api/v1/away":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Location", "https://example.com/")
			w.WriteHeader(http.StatusFound)
		case "/api/v1/signin":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"sign in","code":"signin"}`)
		case "/api/v1/large":
			b, err := io.ReadAll(r.Body)
			t.Logf("got %d bytes: %v", len(b), err)
		}
	})
	for path, want := range map[string]string{
		"/json?a=1&dev_user=bob": `200 {"a":"1"}`,
		"/html":                  `502 "code":"cloud_answer"`,
		"/svg":                   `502 "code":"cloud_answer"`,
		"/away":                  `502 "code":"cloud_answer"`,
		"/signin":                `401 "code":"cloud_signin"`, // not this cotd's "signin"
	} {
		req, _ := http.NewRequest("GET", here.URL+path, nil)
		req.Header.Set("Cookie", "cot_local=mine")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		code, body, _ := strings.Cut(want, " ")
		if !strings.HasPrefix(res.Status, code) || !strings.Contains(string(b), body) {
			t.Errorf("%s: %s %s", path, res.Status, b)
		}
		if res.Header.Get("Set-Cookie") != "" || res.Header.Get("Location") != "" || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s passed on %v", path, res.Header)
		}
	}
	res, err := http.Post(here.URL+"/large", "application/json", strings.NewReader(strings.Repeat("x", 100)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode < 400 {
		t.Errorf("a body over the limit: %s", res.Status)
	}
}

func TestForwardSaysWhenTheServerIsGone(t *testing.T) {
	there := httptest.NewServer(nil)
	there.Close()
	w := httptest.NewRecorder()
	_ = (&Client{URL: there.URL}).Forward(w, httptest.NewRequest("GET", "/", nil), "/sessions", 1)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), CodeOffline) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestForwardSocket(t *testing.T) {
	here := through(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+r.Host || !strings.Contains(r.Header.Get("Cookie"), "sealed") || r.URL.Query().Get("w") != "80" {
			t.Errorf("%s %v", r.URL, r.Header)
		}
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		typ, b, _ := c.ReadMessage()
		_ = c.WriteMessage(typ, append([]byte("echo "), b...))
		_ = c.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "exit 3"))
	})
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(here.URL, "http")+"/sessions/s1/terminal?w=80", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.WriteMessage(websocket.BinaryMessage, []byte("hi"))
	if typ, b, err := c.ReadMessage(); err != nil || typ != websocket.BinaryMessage || string(b) != "echo hi" {
		t.Errorf("%d %q %v", typ, b, err)
	}
	if _, _, err := c.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) || !strings.Contains(err.Error(), "exit 3") {
		t.Errorf("the end: %v", err)
	}
}
