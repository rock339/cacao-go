package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rock339/cacao-go/internal/geoip"
)

func (s *Server) adminGetGeoDBConfig(w http.ResponseWriter, r *http.Request) {
	configs := make([]geoip.Config, 0, 2)
	for _, kind := range []string{"ipdb", "mmdb"} {
		config, err := geoip.LoadConfig(r.Context(), s.Store, kind)
		if err != nil {
			s.writeStoreError(w, err, Unexpected)
			return
		}
		configs = append(configs, config)
	}
	s.writeData(w, map[string]any{"configs": configs})
}

func (s *Server) adminSetGeoDBConfig(w http.ResponseWriter, r *http.Request) {
	var request geoip.Config
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	if err := request.Validate(); err != nil {
		s.writeJSON(w, InvalidRequest, err.Error(), nil)
		return
	}
	if err := geoip.SaveConfig(r.Context(), s.Store, request); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.writeData(w, nil)
}

func (s *Server) adminUpdateGeoDB(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Type string `json:"type"`
	}
	if !bindJSON(r, &request) || !geoip.ValidType(request.Type) {
		s.writeError(w, InvalidRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	if err := s.Geo.Update(ctx, request.Type); err != nil {
		if errors.Is(err, geoip.ErrBusy) {
			s.writeError(w, GeoDBUpdateBusy)
		} else {
			s.writeJSON(w, GeoDBUpdateFailed, err.Error(), nil)
		}
		return
	}
	config, err := geoip.LoadConfig(r.Context(), s.Store, request.Type)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.writeData(w, map[string]any{"lastSuccessAt": config.LastSuccessAt})
}
