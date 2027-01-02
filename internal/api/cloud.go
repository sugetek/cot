package api

import (
	"net/http"
	"strings"

	"github.com/sugetek/cot/internal/cloud"
	"github.com/sugetek/cot/internal/store"
)

// cloudRequests are what the page of a local cotd may ask the server for: what
// it takes to show a session, work in it and start one. Nothing that manages
// the server or gives out credentials.
var cloudRequests = []string{
	"GET /sessions", "POST /sessions",
	"GET /sessions/{id}", "DELETE /sessions/{id}",
	"GET /sessions/{id}/changes", "GET /sessions/{id}/files", "GET /sessions/{id}/work",
	"GET /sessions/{id}/file", "PUT /sessions/{id}/file",
	"GET /sessions/{id}/image", "GET /sessions/{id}/images/{image}", "GET /sessions/{id}/attachments/{file}",
	"GET /sessions/{id}/events", "GET /sessions/{id}/terminal",
	"POST /sessions/{id}/queue/{message}/send", "DELETE /sessions/{id}/queue/{message}",
	"GET /environments", "GET /environments/{name}",
	"GET /harnesses", "GET /harness-options", "GET /auth", "GET /auto-mode",
	"GET /memory", "POST /memory/undo",
	"GET /projects", "POST /projects", "GET /projects/{id}", "PUT /projects/{id}",
	"PUT /projects/{id}/state", "POST /projects/{id}/restart",
	"POST /projects/{id}/starts/{start}", "DELETE /projects/{id}/starts/{start}", "PUT /projects/{id}/threads/{session}/done",
	"GET /projects/{id}/memory", "PUT /projects/{id}/memory/text",
	"POST /projects/{id}/files", "GET /projects/{id}/files/{file}", "DELETE /projects/{id}/files/{file}",
	"PUT /projects/{id}/members/{user}", "DELETE /projects/{id}/members/{user}", "DELETE /projects/{id}",
	"GET /github/repos", "GET /github/branches",
}

var cloudActions = []string{"prompt", "title", "seen", "cancel", "permission", "mode", "config", "agent", "fork", "stop", "resume", "learning", "project"}

// cloudRoutes passes these on under /local/cloud/api.
func (s *Server) cloudRoutes(m *http.ServeMux, v string) {
	all := cloudRequests
	for _, a := range cloudActions {
		all = append(all[:len(all):len(all)], "POST /sessions/{id}/"+a)
	}
	for _, route := range all {
		method, path, _ := strings.Cut(route, " ")
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		m.HandleFunc(method+" "+v+"/local/cloud/api"+path, s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
			c, err := s.Svc.CloudClient(r.Context(), u)
			if err != nil {
				return nil, err
			}
			to := make([]string, len(parts))
			for i, p := range parts {
				if to[i] = p; strings.HasPrefix(p, "{") {
					to[i] = r.PathValue(strings.Trim(p, "{}"))
				}
				if to[i] == "." || to[i] == ".." { // no way out of the list
					return nil, store.ErrNotFound
				}
			}
			if path == "/sessions/{id}/terminal" {
				err = c.ForwardSocket(w, r, cloud.PathOf(to...))
			} else {
				err = c.Forward(w, r, cloud.PathOf(to...), maxMessage)
			}
			if err != nil {
				s.Log.Info("the server did not answer", "path", r.URL.Path, "err", err)
			}
			return hijacked, nil
		}))
	}
}
