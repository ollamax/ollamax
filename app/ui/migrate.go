//go:build windows || darwin

package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/ollamax/ollamax/localfeatures"
)

type MigrateModelsRequest struct {
	From         string `json:"from"`
	To           string `json:"to"`
	DeleteSource bool   `json:"deleteSource"`
}

type MigrateModelsResponse = localfeatures.MigrateModelsResult

func (s *Server) migrateModels(w http.ResponseWriter, r *http.Request) error {
	var req MigrateModelsRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		return writeHFError(w, http.StatusBadRequest, "invalid request body")
	}
	res, err := localfeatures.MigrateModels(req.From, req.To, req.DeleteSource)
	if err != nil {
		var verr *localfeatures.ValidationError
		if errors.As(err, &verr) {
			return writeHFError(w, http.StatusBadRequest, verr.Msg)
		}
		return writeHFError(w, http.StatusInternalServerError, err.Error())
	}

	// Apply the settings change through GUI's Store and restart its managed daemon.
	to := res.To
	if s.Store != nil {
		settings, err := s.Store.Settings()
		if err != nil {
			return err
		}
		settings.Models = to
		if err := s.Store.SetSettings(settings); err != nil {
			return err
		}
	}
	if s.Restart != nil {
		s.Restart()
	}

	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(res)
}
