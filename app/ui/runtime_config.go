//go:build windows || darwin

package ui

import (
	"encoding/json"
	"net"
	"net/http"
	"os"

	appserver "github.com/ollamax/ollamax/app/server"
)

type runtimeConfigResponse struct {
	Config        appserver.RuntimeConfig `json:"config"`
	Saved         bool                    `json:"saved"`
	ServeHostEnv  string                  `json:"serveHostEnv"`
	InternalHost  string                  `json:"internalHost"`
	APIOpenAIBase string                  `json:"apiOpenAIBase"` // http://127.0.0.1:PORT/v1
	APIAnthropic  string                  `json:"apiAnthropic"`  // http://127.0.0.1:PORT
	LanIPs        []string                `json:"lanIPs"`
}

func lanIPv4s() []string {
	out := []string{}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 != nil {
			out = append(out, ip4.String())
		}
	}
	return out
}

func buildRuntimeConfigResponse(cfg appserver.RuntimeConfig, saved bool) runtimeConfigResponse {
	serveEnv := cfg.ServeHostEnv()
	internal := cfg.InternalHostEnv()
	return runtimeConfigResponse{
		Config:        cfg,
		Saved:         saved,
		ServeHostEnv:  serveEnv,
		InternalHost:  internal,
		APIOpenAIBase: "http://" + internal + "/v1",
		APIAnthropic:  "http://" + internal,
		LanIPs:        lanIPv4s(),
	}
}

func (s *Server) getRuntimeConfig(w http.ResponseWriter, r *http.Request) error {
	cfg, saved, err := appserver.LoadRuntimeConfig()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(buildRuntimeConfigResponse(cfg, saved))
}

// updateRuntimeConfig merges a partial JSON patch, validates, persists, and
// restarts the managed inference server so the new OLLAMAX_* env takes effect.
func (s *Server) updateRuntimeConfig(w http.ResponseWriter, r *http.Request) error {
	var patch map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		return err
	}
	cfg, err := appserver.MergeRuntimeConfig(patch)
	if err != nil {
		return err
	}
	if err := appserver.SaveRuntimeConfig(cfg); err != nil {
		return err
	}
	// Point this GUI process's inference client and reverse proxy at the new
	// daemon endpoint immediately (ConnectableHost maps wildcards to loopback).
	if err := os.Setenv("OLLAMAX_HOST", cfg.ServeHostEnv()); err != nil {
		return err
	}
	if s.Restart != nil {
		s.Restart()
	}

	// Re-read saved flag (always true after SaveRuntimeConfig succeeded).
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(buildRuntimeConfigResponse(cfg, true))
}
