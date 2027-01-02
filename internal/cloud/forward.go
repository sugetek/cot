package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// The page of a local cotd shows the server's sessions through these. That page
// can start agents on the user's computer, so an answer reaches it only as
// data: never as a document, a script, a cookie or a redirect.

// Codes of the answers that say why the server did not give one.
const (
	CodeOffline = "cloud_offline"
	CodeSignIn  = "cloud_signin"
	codeAnswer  = "cloud_answer"
)

var passed = map[string]bool{
	"application/json": true, "text/event-stream": true,
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true,
}

func refuse(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg, "code": code})
}

func query(r *http.Request) string {
	q := r.URL.Query()
	q.Del("dev_user") // of this cotd, not of the server
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// Forward passes r on to path of the server's API, as the user, and the answer
// back. limit is for the body.
func (c *Client) Forward(w http.ResponseWriter, r *http.Request, path string, limit int64) error {
	var body io.Reader
	if r.Method != http.MethodGet {
		body = http.MaxBytesReader(w, r.Body, limit)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, c.URL+"/api/v1"+path+query(r), body)
	if err != nil {
		return err
	}
	req.Header.Set(requestHeader, "1")
	req.Header.Set("Origin", c.URL) // the address that people open, for links back to it
	// Set here, the encoding passes through as it is.
	for _, h := range []string{"Accept", "Accept-Encoding", "Content-Type", "Last-Event-ID"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	if c.Cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: c.Cookie})
	}
	res, err := c.http().Do(req)
	if err != nil {
		if errors.Is(r.Context().Err(), context.Canceled) {
			return err
		}
		err = noAnswer(c.URL, err)
		refuse(w, http.StatusBadGateway, CodeOffline, err.Error())
		return err
	}
	defer res.Body.Close()
	typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		err = c.answer(res, nil)
		if errors.Is(err, ErrSignIn) {
			refuse(w, http.StatusUnauthorized, CodeSignIn, "Your sign-in to the server has ended. Sign in again in Settings → Cloud.")
		} else {
			refuse(w, http.StatusBadGateway, codeAnswer, err.Error())
		}
		return err
	case !passed[typ] || (res.StatusCode >= 300 && res.StatusCode < 400):
		err = &Error{Status: res.StatusCode, Msg: c.URL + " gave an answer that Cot does not know (" + res.Status + "). Update Cot there and on this computer"}
		refuse(w, http.StatusBadGateway, codeAnswer, err.Error())
		return err
	}
	h := w.Header()
	h.Set("Content-Type", typ)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	for _, k := range []string{"Content-Encoding", "Cache-Control"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	h.Add("Vary", "Accept-Encoding")
	w.WriteHeader(res.StatusCode)
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return nil // the page is gone
			}
			if fl != nil {
				fl.Flush() // events are to be seen as they come
			}
		}
		if err != nil {
			return nil
		}
	}
}

// ForwardSocket passes a terminal on: r is a WebSocket, and so is path of the
// server's API.
func (c *Client) ForwardSocket(w http.ResponseWriter, r *http.Request, path string) error {
	h := http.Header{"Origin": {c.URL}}
	if c.Cookie != "" {
		h.Set("Cookie", (&http.Cookie{Name: sessionCookie, Value: c.Cookie}).String())
	}
	d := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: time.Minute, // a paused session starts first
		NetDialContext: (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext}
	there, res, err := d.DialContext(r.Context(), "ws"+strings.TrimPrefix(c.URL, "http")+"/api/v1"+path+query(r), h)
	if err != nil {
		if res != nil {
			err = c.answer(res, nil)
			if errors.Is(err, ErrSignIn) {
				refuse(w, http.StatusUnauthorized, CodeSignIn, err.Error())
				return err
			}
		} else {
			err = noAnswer(c.URL, err)
		}
		refuse(w, http.StatusBadGateway, CodeOffline, err.Error())
		return err
	}
	defer there.Close()
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }} // the web listener's guard did
	here, err := up.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	defer here.Close()
	done := make(chan struct{}, 2)
	pipe := func(to, from *websocket.Conn) {
		defer func() { done <- struct{}{} }()
		for {
			typ, data, err := from.ReadMessage()
			if err != nil {
				code, text := websocket.CloseGoingAway, ""
				var ce *websocket.CloseError
				if errors.As(err, &ce) && ce.Code != websocket.CloseNoStatusReceived && ce.Code != websocket.CloseAbnormalClosure {
					code, text = ce.Code, ce.Text
				}
				_ = to.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, text), time.Now().Add(time.Second))
				return
			}
			if to.WriteMessage(typ, data) != nil {
				return
			}
		}
	}
	go pipe(there, here)
	go pipe(here, there)
	<-done
	return nil
}

// PathOf escapes the parts of a path.
func PathOf(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("/" + url.PathEscape(p))
	}
	return b.String()
}
