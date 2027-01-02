package api

import (
	"net/http"
	"strings"

	"github.com/sugetek/cot/internal/cloud"
	"github.com/sugetek/cot/internal/store"
)

// cloudRequests are what the page of a local cotd may ask the server for: what
// it takes to show a session, work in it and start one, and the server's
// settings. The server decides what the user may do there. Automations are not
// in the list, as they have no page here.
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
	"GET /memory", "PUT /memory", "PUT /memory/text", "POST /memory/undo",
	"GET /projects", "POST /projects", "GET /projects/{id}", "PUT /projects/{id}",
	"PUT /projects/{id}/state", "POST /projects/{id}/restart",
	"POST /projects/{id}/starts/{start}", "DELETE /projects/{id}/starts/{start}", "PUT /projects/{id}/threads/{session}/done",
	"GET /projects/{id}/memory", "PUT /projects/{id}/memory/text",
	"POST /projects/{id}/files", "GET /projects/{id}/files/{file}", "DELETE /projects/{id}/files/{file}",
	"PUT /projects/{id}/members/{user}", "DELETE /projects/{id}/members/{user}", "DELETE /projects/{id}",
	"GET /github/repos", "GET /github/branches",
	// Settings.
	"GET /whoami", "GET /quota", "GET /storage", "GET /audit",
	"PUT /auth/{harness}/token", "POST /auth/{harness}/check", "DELETE /auth/{harness}", "GET /auth/{harness}/login",
	"GET /fallback", "PUT /fallback", "PUT /auto-mode",
	"GET /secrets", "PUT /secrets", "DELETE /secrets",
	"GET /skills", "PUT /skills", "PUT /skills/archive", "DELETE /skills",
	"GET /mcp-servers", "PUT /mcp-servers", "DELETE /mcp-servers",
	"POST /environments", "PUT /environments/{name}", "DELETE /environments/{name}", "PUT /environments/{name}/egress",
	"PUT /environments/{name}/maintainers/{user}", "DELETE /environments/{name}/maintainers/{user}",
	"GET /system/update", "POST /system/update",
	"GET /users", "POST /users", "DELETE /users/{id}", "PUT /users/{id}/role", "PUT /users/{id}/max-running",
	"PUT /users/{id}/tailscale", "PUT /users/{id}/signin-email",
	"GET /runners", "POST /runners", "DELETE /runners/{name}", "PUT /runners/{name}/users",
	"GET /runner-invites", "DELETE /runner-invites/{name}",
	"GET /github-app", "PUT /github-app", "DELETE /github-app", "POST /github-app/manifest",
	"GET /github-app/installations", "POST /github-app/sync",
}

// cloudSockets are the requests among them that open a terminal.
var cloudSockets = map[string]bool{"/sessions/{id}/terminal": true, "/auth/{harness}/login": true}

var cloudActions = []string{"prompt", "title", "seen", "cancel", "permission", "mode", "config", "agent", "fork", "stop", "resume", "learning", "project", "free"}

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
			if cloudSockets[path] {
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
