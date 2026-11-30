package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/rock339/cacao-go/internal/store"
)

func (s *Server) deviceShow(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	devices, err := s.Store.DevicesByUser(r.Context(), user.ID)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	type deviceInfo struct {
		DevID          int64  `json:"devid"`
		NetID          int64  `json:"netid"`
		IP             string `json:"ip"`
		Online         bool   `json:"online"`
		RX             uint64 `json:"rx"`
		TX             uint64 `json:"tx"`
		OS             string `json:"os"`
		Version        string `json:"version"`
		Hostname       string `json:"hostname"`
		Country        string `json:"country"`
		Region         string `json:"region"`
		LastActiveTime string `json:"lastActiveTime"`
	}
	response := make([]deviceInfo, 0, len(devices))
	for _, device := range devices {
		response = append(response, deviceInfo{
			DevID:          device.ID,
			NetID:          device.NetID,
			IP:             device.IP,
			Online:         device.Online,
			RX:             device.RX,
			TX:             device.TX,
			OS:             device.OS,
			Version:        device.Version,
			Hostname:       device.Hostname,
			Country:        device.Country,
			Region:         device.Region,
			LastActiveTime: device.UpdatedAt.Format(time.DateTime),
		})
	}
	s.writeData(w, map[string]any{"devices": response})
}

func (s *Server) deviceUpdate(w http.ResponseWriter, r *http.Request) {
	var request struct {
		DevID int64  `json:"devid"`
		IP    string `json:"ip"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	if request.DevID == 0 || request.IP == "" {
		s.writeError(w, InvalidRequest)
		return
	}
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	device, err := s.Runtime.UpdateDeviceIP(r.Context(), user.ID, request.DevID, request.IP)
	if err != nil {
		s.writeStoreError(w, err, DeviceNotExists)
		return
	}
	s.writeData(w, map[string]any{"devid": device.ID, "ip": device.IP})
}

func (s *Server) deviceDelete(w http.ResponseWriter, r *http.Request) {
	var request struct {
		DevID int64 `json:"devid"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	device, err := s.Store.DeviceByID(r.Context(), request.DevID)
	if err != nil {
		s.writeStoreError(w, err, DeviceNotExists)
		return
	}
	if device.Online {
		s.writeError(w, CannotDeleteOnlineDevice)
		return
	}
	network, err := s.Store.NetByID(r.Context(), device.NetID)
	if err != nil {
		s.writeStoreError(w, err, DeviceNotExists)
		return
	}
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	if network.UserID != user.ID {
		s.writeError(w, DeviceNotExists)
		return
	}
	if err := s.Store.DeleteDevice(r.Context(), device.ID); err != nil {
		if errors.Is(err, store.ErrDeviceOnline) {
			s.writeError(w, CannotDeleteOnlineDevice)
		} else {
			s.writeStoreError(w, err, DeviceNotExists)
		}
		return
	}
	s.writeData(w, nil)
}
