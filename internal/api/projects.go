package api

import (
	"context"
	"net/http"

	"github.com/sugetek/cot/internal/service"
	"github.com/sugetek/cot/internal/store"
)

func (s *Server) projectRoutes(m *http.ServeMux, v string) {
	svc := s.Svc
	p := v + "/projects/{id}"
	m.HandleFunc("GET "+v+"/projects", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.ListProjects(r.Context(), u)
	}))
	m.HandleFunc("POST "+v+"/projects", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req service.ProjectReq
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return svc.CreateProject(context.WithoutCancel(r.Context()), u, req)
	}))
	m.HandleFunc("GET "+p, s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.GetProject(r.Context(), u, r.PathValue("id"))
	}))
	m.HandleFunc("PUT "+p, s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req service.ProjectReq
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return svc.UpdateProject(r.Context(), u, r.PathValue("id"), req)
	}))
	m.HandleFunc("DELETE "+p, s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return nil, svc.DeleteProject(r.Context(), u, r.PathValue("id"))
	}))
	m.HandleFunc("PUT "+p+"/state", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req struct {
			State string `json:"state"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, svc.SetProjectState(context.WithoutCancel(r.Context()), u, r.PathValue("id"), req.State)
	}))
	m.HandleFunc("POST "+p+"/restart", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.RestartProject(context.WithoutCancel(r.Context()), u, r.PathValue("id"))
	}))
	m.HandleFunc("PUT "+p+"/members/{user}", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.SetProjectMember(r.Context(), u, r.PathValue("id"), r.PathValue("user"), true)
	}))
	// Members take themselves out, and the owner anyone.
	m.HandleFunc("DELETE "+p+"/members/{user}", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		if u != nil && r.PathValue("user") == u.ID {
			return nil, svc.LeaveProject(r.Context(), u, r.PathValue("id"))
		}
		return svc.SetProjectMember(r.Context(), u, r.PathValue("id"), r.PathValue("user"), false)
	}))
	m.HandleFunc("POST "+p+"/starts/{start}", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return nil, svc.StartSuggested(context.WithoutCancel(r.Context()), u, r.PathValue("id"), r.PathValue("start"))
	}))
	m.HandleFunc("DELETE "+p+"/starts/{start}", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return nil, svc.DismissStart(r.Context(), u, r.PathValue("id"), r.PathValue("start"))
	}))
	m.HandleFunc("PUT "+p+"/threads/{session}/done", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req struct {
			Done bool `json:"done"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, svc.SetThreadDone(r.Context(), u, r.PathValue("id"), r.PathValue("session"), req.Done)
	}))
	m.HandleFunc("GET "+p+"/memory", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.GetProjectMemory(r.Context(), u, r.PathValue("id"))
	}))
	m.HandleFunc("PUT "+p+"/memory/text", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req struct {
			Text    string `json:"text"`
			BasedOn string `json:"based_on"` // the updated_at that was edited
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, svc.SetProjectMemory(r.Context(), u, r.PathValue("id"), req.Text, req.BasedOn)
	}))
	m.HandleFunc("POST "+p+"/files", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req service.NewFile
		if err := decodeMax(r, &req, maxMessage); err != nil {
			return nil, err
		}
		return svc.AddProjectFile(r.Context(), u, r.PathValue("id"), req)
	}))
	m.HandleFunc("GET "+p+"/files/{file}", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.ProjectFile(r.Context(), u, r.PathValue("id"), r.PathValue("file"))
	}))
	m.HandleFunc("DELETE "+p+"/files/{file}", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return nil, svc.DeleteProjectFile(r.Context(), u, r.PathValue("id"), r.PathValue("file"))
	}))
	m.HandleFunc("POST "+v+"/sessions/{id}/project", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req struct {
			Project string `json:"project"` // "" takes it out
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, svc.SetSessionProject(r.Context(), u, r.PathValue("id"), req.Project)
	}))
}
