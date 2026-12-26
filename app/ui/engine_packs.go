//go:build windows || darwin

package ui

import (
	"encoding/json"
	"net/http"

	"github.com/ollamax/ollamax/engineplugins"
)

func (s *Server) packManager() *engineplugins.PackManager {
	if s.EnginePacks != nil {
		return s.EnginePacks
	}
	return engineplugins.DefaultPackManager
}

type enginePackView struct {
	engineplugins.PackSpec
	Installed       bool                  `json:"installed"`
	InstalledEngine *engineplugins.Engine `json:"installedEngine,omitempty"`
}

// listEnginePacks handles GET /api/v1/plugins/engine-packs: the catalog of
// official llama.cpp acceleration builds merged with local install status.
func (s *Server) listEnginePacks(w http.ResponseWriter, _ *http.Request) error {
	mgr := s.packManager()
	var specs []engineplugins.PackSpec
	if mgr.Catalog != nil {
		specs = mgr.Catalog
	} else {
		specs = engineplugins.Catalog()
	}
	installed := map[string]engineplugins.Engine{}
	for _, engine := range engineplugins.List() {
		installed[engine.ID] = engine
	}
	views := make([]enginePackView, 0, len(specs))
	for _, spec := range specs {
		view := enginePackView{PackSpec: spec}
		if engine, ok := installed[spec.EngineID]; ok {
			view.Installed = true
			e := engine
			view.InstalledEngine = &e
		}
		views = append(views, view)
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{
		"release": engineplugins.PackRelease,
		"packs":   views,
		"jobs":    mgr.List(),
	})
}

// startEnginePackInstall handles POST /api/v1/plugins/engine-packs/{id}/install.
func (s *Server) startEnginePackInstall(w http.ResponseWriter, r *http.Request) error {
	job, err := s.packManager().Start(r.PathValue("id"))
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) getEnginePackJob(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.packManager().Get(r.PathValue("jobId"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "engine pack job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) cancelEnginePackJob(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.packManager().Cancel(r.PathValue("jobId"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "engine pack job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}
