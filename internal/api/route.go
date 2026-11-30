package api

import (
	"net"
	"net/http"
	"net/netip"

	"github.com/rock339/cacao-go/internal/store"
)

func validIPv4(value string) bool {
	addr, err := netip.ParseAddr(value)
	return err == nil && addr.Is4()
}

func validMask(value string) bool {
	addr, err := netip.ParseAddr(value)
	if err != nil || !addr.Is4() {
		return false
	}
	ones, bits := net.IPMask(addr.AsSlice()).Size()
	return bits == 32 && ones >= 0
}

func (s *Server) routeShow(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	routes, err := s.Store.RoutesByUser(r.Context(), user.ID)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	type routeInfo struct {
		RouteID  int64  `json:"routeid"`
		NetID    int64  `json:"netid"`
		DevAddr  string `json:"devaddr"`
		DevMask  string `json:"devmask"`
		DstAddr  string `json:"dstaddr"`
		DstMask  string `json:"dstmask"`
		NextHop  string `json:"nexthop"`
		Priority int    `json:"priority"`
	}
	response := make([]routeInfo, 0, len(routes))
	for _, route := range routes {
		response = append(response, routeInfo{
			RouteID:  route.ID,
			NetID:    route.NetID,
			DevAddr:  route.DevAddr,
			DevMask:  route.DevMask,
			DstAddr:  route.DstAddr,
			DstMask:  route.DstMask,
			NextHop:  route.NextHop,
			Priority: route.Priority,
		})
	}
	s.writeData(w, map[string]any{"routes": response})
}

func (s *Server) routeInsert(w http.ResponseWriter, r *http.Request) {
	var request struct {
		NetID    int64  `json:"netid"`
		DevAddr  string `json:"devaddr"`
		DevMask  string `json:"devmask"`
		DstAddr  string `json:"dstaddr"`
		DstMask  string `json:"dstmask"`
		NextHop  string `json:"nexthop"`
		Priority int    `json:"priority"`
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
		s.writeStoreError(w, err, RouteNotExists)
		return
	}
	if network.UserID != user.ID {
		s.writeError(w, RouteNotExists)
		return
	}
	if !validIPv4(request.DevAddr) || !validMask(request.DevMask) || !validIPv4(request.DstAddr) ||
		!validMask(request.DstMask) || !validIPv4(request.NextHop) {
		s.writeError(w, InvalidIPAddress)
		return
	}
	route := store.Route{
		NetID:    request.NetID,
		DevAddr:  request.DevAddr,
		DevMask:  request.DevMask,
		DstAddr:  request.DstAddr,
		DstMask:  request.DstMask,
		NextHop:  request.NextHop,
		Priority: request.Priority,
	}
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	if err := s.Store.CreateRoute(r.Context(), &route); err != nil {
		s.writeStoreError(w, err, RouteNotExists)
		return
	}
	s.Runtime.ReloadNet(network.ID)
	s.writeData(w, map[string]any{
		"routeid":  route.ID,
		"netid":    route.NetID,
		"devaddr":  route.DevAddr,
		"devmask":  route.DevMask,
		"dstaddr":  route.DstAddr,
		"dstmask":  route.DstMask,
		"nexthop":  route.NextHop,
		"priority": route.Priority,
	})
}

func (s *Server) routeDelete(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RouteID int64 `json:"routeid"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	route, err := s.Store.RouteByID(r.Context(), request.RouteID)
	if err != nil {
		s.writeStoreError(w, err, RouteNotExists)
		return
	}
	network, err := s.Store.NetByID(r.Context(), route.NetID)
	if err != nil {
		s.writeStoreError(w, err, RouteNotExists)
		return
	}
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	if network.UserID != user.ID {
		s.writeError(w, RouteNotExists)
		return
	}
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	if err := s.Store.DeleteRoute(r.Context(), route.ID); err != nil {
		s.writeStoreError(w, err, RouteNotExists)
		return
	}
	s.Runtime.ReloadNet(network.ID)
	s.writeData(w, nil)
}
