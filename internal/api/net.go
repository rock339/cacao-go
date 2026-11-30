package api

import (
	"errors"
	"net/http"

	"github.com/rock339/cacao-go/internal/candy"
	"github.com/rock339/cacao-go/internal/store"
)

const minNetworkPasswordLength = 8

func validNetName(name string) bool {
	if name == "@" {
		return true
	}
	if len(name) < 3 || len(name) > 32 {
		return false
	}
	return candy.IsAlphaNumeric(name)
}

func (s *Server) validNetworkSettings(w http.ResponseWriter, request netRequest) bool {
	if len(request.Password) < minNetworkPasswordLength {
		s.writeJSON(w, InvalidPassword, "network password must be at least 8 characters", nil)
		return false
	}
	if request.Lease > candy.MaxLeaseDays {
		s.writeJSON(w, InvalidRequest, "lease must be between 0 and 36500 days", nil)
		return false
	}
	return true
}

func (s *Server) netShow(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	nets, err := s.Store.NetsByUser(r.Context(), user.ID)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	type netInfo struct {
		NetID     int64  `json:"netid"`
		NetName   string `json:"netname"`
		Password  string `json:"password"`
		DHCP      string `json:"dhcp"`
		Broadcast bool   `json:"broadcast"`
		Lease     uint   `json:"lease"`
	}
	response := make([]netInfo, 0, len(nets))
	for _, network := range nets {
		response = append(response, netInfo{
			NetID:     network.ID,
			NetName:   network.Name,
			Password:  network.Password,
			DHCP:      network.DHCP,
			Broadcast: network.Broadcast,
			Lease:     network.Lease,
		})
	}
	s.writeData(w, map[string]any{"nets": response})
}

type netRequest struct {
	NetID     int64  `json:"netid"`
	NetName   string `json:"netname"`
	Password  string `json:"password"`
	DHCP      string `json:"dhcp"`
	Broadcast bool   `json:"broadcast"`
	Lease     uint   `json:"lease"`
}

func (s *Server) netInsert(w http.ResponseWriter, r *http.Request) {
	var request netRequest
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	if !validNetName(request.NetName) {
		s.writeError(w, InvalidNetworkName)
		return
	}
	if !candy.ValidDHCP(request.DHCP) {
		s.writeError(w, InvalidDhcp)
		return
	}
	if user.Name == "@" && request.NetName != "@" {
		s.writeError(w, InvalidNetworkName)
		return
	}
	if !s.validNetworkSettings(w, request) {
		return
	}
	network := store.Net{
		UserID:    user.ID,
		Name:      request.NetName,
		Password:  request.Password,
		DHCP:      request.DHCP,
		Broadcast: request.Broadcast,
		Lease:     request.Lease,
	}
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	if err := s.Store.CreateNet(r.Context(), &network); err != nil {
		s.writeStoreError(w, err, NetworkNotExists)
		return
	}
	if err := s.Runtime.InsertNet(network); err != nil {
		s.Logger.Error("register network runtime; rolling back the database record", "network", network.ID, "error", err)
		if rollbackErr := s.Store.DeleteNet(r.Context(), network.ID, user.ID); rollbackErr != nil {
			s.Logger.Error("rollback new network", "network", network.ID, "error", rollbackErr)
		}
		s.writeError(w, Unexpected)
		return
	}
	s.writeData(w, map[string]any{
		"netid":     network.ID,
		"netname":   network.Name,
		"password":  network.Password,
		"dhcp":      network.DHCP,
		"broadcast": network.Broadcast,
		"lease":     network.Lease,
	})
}

func (s *Server) netEdit(w http.ResponseWriter, r *http.Request) {
	var request netRequest
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	if !validNetName(request.NetName) {
		s.writeError(w, InvalidNetworkName)
		return
	}
	if !candy.ValidDHCP(request.DHCP) {
		s.writeError(w, InvalidDhcp)
		return
	}
	if user.Name == "@" && request.NetName != "@" {
		s.writeError(w, InvalidNetworkName)
		return
	}
	if !s.validNetworkSettings(w, request) {
		return
	}
	network, err := s.Store.NetByID(r.Context(), request.NetID)
	if err != nil {
		s.writeStoreError(w, err, NetworkNotExists)
		return
	}
	if network.UserID != user.ID {
		s.writeError(w, NetworkNotExists)
		return
	}
	original := network
	network.Name = request.NetName
	network.Password = request.Password
	network.DHCP = request.DHCP
	network.Broadcast = request.Broadcast
	network.Lease = request.Lease
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	if err := s.Store.UpdateNet(r.Context(), &network); err != nil {
		s.writeStoreError(w, err, NetworkNotExists)
		return
	}
	if err := s.Runtime.UpdateNet(network); err != nil {
		s.Logger.Error("replace network runtime; reverting", "network", network.ID, "error", err)
		if revertErr := s.Store.UpdateNet(r.Context(), &original); revertErr != nil {
			s.Logger.Error("revert network database record", "network", network.ID, "error", revertErr)
		} else if insertErr := s.Runtime.InsertNet(original); insertErr != nil {
			s.Logger.Error("restore network runtime", "network", network.ID, "error", insertErr)
		}
		s.writeError(w, Unexpected)
		return
	}
	s.writeData(w, map[string]any{
		"netid":     network.ID,
		"netname":   network.Name,
		"password":  network.Password,
		"dhcp":      network.DHCP,
		"broadcast": network.Broadcast,
		"lease":     network.Lease,
	})
}

func (s *Server) netDelete(w http.ResponseWriter, r *http.Request) {
	var request struct {
		NetID int64 `json:"netid"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	network, err := s.Store.NetByID(r.Context(), request.NetID)
	if err != nil {
		s.writeStoreError(w, err, NetworkNotExists)
		return
	}
	if network.UserID != user.ID {
		s.writeError(w, NetworkNotExists)
		return
	}
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	if err := s.Store.DeleteNet(r.Context(), network.ID, user.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, NetworkNotExists)
		} else {
			s.writeStoreError(w, err, NetworkNotExists)
		}
		return
	}
	s.Runtime.DeleteNet(network.ID)
	s.writeData(w, map[string]any{"id": network.ID})
}
