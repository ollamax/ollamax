//go:build windows || darwin

package ui

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/ollamax/ollamax/localfeatures"
)

// PathSettings and PathsView are aliases of the shared localfeatures types so
// GUI and CLI persist the exact same settings.
type PathSettings = localfeatures.PathSettings
type PathsView = localfeatures.PathsView

func DefaultHFDownloadsDir() string     { return localfeatures.DefaultHFDownloadsDir() }
func DefaultConverterOutputDir() string { return localfeatures.DefaultConverterOutputDir() }
func HFDownloadsDir() string            { return localfeatures.HFDownloadsDir() }
func ConverterOutputDir() string        { return localfeatures.ConverterOutputDir() }
func sameDirPath(a, b string) bool      { return localfeatures.SameDirPath(a, b) }
func validateUserDir(raw string) (string, error) {
	return localfeatures.ValidateUserDir(raw)
}

func (s *Server) getPaths(w http.ResponseWriter, _ *http.Request) error {
	settings, err := s.Store.Settings()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(localfeatures.BuildPathsView(settings.Models))
}

func (s *Server) setPaths(w http.ResponseWriter, r *http.Request) error {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&raw); err != nil {
		return writeHFError(w, http.StatusBadRequest, "invalid request body")
	}
	var hfDir, convDir *string
	if v, ok := raw["hfDownloadsDir"]; ok {
		var str string
		if err := json.Unmarshal(v, &str); err != nil {
			return writeHFError(w, http.StatusBadRequest, "invalid hfDownloadsDir")
		}
		hfDir = &str
	}
	if v, ok := raw["converterOutputDir"]; ok {
		var str string
		if err := json.Unmarshal(v, &str); err != nil {
			return writeHFError(w, http.StatusBadRequest, "invalid converterOutputDir")
		}
		convDir = &str
	}
	if _, err := localfeatures.UpdatePathSettings(hfDir, convDir); err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	settings, err := s.Store.Settings()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(localfeatures.BuildPathsView(settings.Models))
}
