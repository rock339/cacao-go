package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/rock339/cacao-go/internal/auth"
	"github.com/rock339/cacao-go/internal/candy"
	"github.com/rock339/cacao-go/internal/store"
)

func (s *Server) adminShowUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	stats, err := s.Store.AllUserStats(r.Context())
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	type userInfo struct {
		UserID         int64  `json:"userid"`
		Username       string `json:"username"`
		Role           string `json:"role"`
		RegTime        string `json:"regtime"`
		LastActiveTime string `json:"lastActiveTime"`
		NetNum         uint64 `json:"netnum"`
		DevNum         uint64 `json:"devnum"`
		RxSum          uint64 `json:"rxsum"`
		TxSum          uint64 `json:"txsum"`
	}
	response := make([]userInfo, 0, len(users))
	for _, user := range users {
		value := stats[user.ID]
		response = append(response, userInfo{
			UserID:         user.ID,
			Username:       user.Name,
			Role:           user.Role,
			RegTime:        user.CreatedAt.Format(time.DateTime),
			LastActiveTime: user.UpdatedAt.Format(time.DateTime),
			NetNum:         value.NetNum,
			DevNum:         value.DevNum,
			RxSum:          value.RX,
			TxSum:          value.TX,
		})
	}
	s.writeData(w, map[string]any{"users": response})
}

func (s *Server) adminAddUser(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	if request.Username == "@" || !candy.IsValidUsername(request.Username) {
		s.writeError(w, InvalidUsername)
		return
	}
	if len(request.Password) == 0 {
		s.writeError(w, InvalidPassword)
		return
	}
	password, err := auth.HashPassword(request.Password)
	if err != nil {
		s.writeError(w, InvalidPassword)
		return
	}
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	user, network, err := s.Store.RegisterUser(r.Context(), store.User{
		Name:     request.Username,
		Password: password,
		Token:    auth.NewToken(),
	}, store.Net{
		Name:      "@",
		Password:  auth.RandomString(8),
		DHCP:      "192.168.202.0/24",
		Broadcast: true,
	}, true)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	if network != nil {
		if err := s.Runtime.InsertNet(*network); err != nil {
			s.Logger.Error("admin add user runtime network", "network", network.ID, "error", err)
		}
	}
	// The administrator does not receive this user's session token.
	s.Store.ForgetSession(user.Token)
	s.writeData(w, map[string]any{"name": user.Name, "role": user.Role})
}

func (s *Server) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	var request struct {
		UserID int64 `json:"userid"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	current := userFrom(r)
	if current == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	if request.UserID == current.ID {
		s.writeError(w, CannotDeleteAdmin)
		return
	}
	s.Runtime.ConfigMu.Lock()
	defer s.Runtime.ConfigMu.Unlock()
	ids, err := s.Store.DeleteUserTree(r.Context(), request.UserID, nil)
	if err != nil {
		s.writeStoreError(w, err, UserNotExists)
		return
	}
	for _, id := range ids {
		s.Runtime.DeleteNet(id)
	}
	s.writeData(w, nil)
}

func (s *Server) adminUpdateUserPassword(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	if !candy.IsValidUsername(request.Username) {
		s.writeError(w, InvalidUsername)
		return
	}
	if len(request.Password) == 0 {
		s.writeError(w, InvalidPassword)
		return
	}
	user, err := s.Store.FindUserByName(r.Context(), request.Username)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, UserNotExists)
		} else {
			s.writeStoreError(w, err, UserNotExists)
		}
		return
	}
	password, err := auth.HashPassword(request.Password)
	if err != nil {
		s.writeError(w, InvalidPassword)
		return
	}
	token := auth.NewToken()
	if err := s.Store.UpdateCredentials(r.Context(), user.ID, user.Password, user.Token, password, token, user.IP); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	// The target user must log in again; do not keep an unused session entry.
	s.Store.ForgetSession(token)
	s.writeData(w, nil)
}

func (s *Server) configValue(w http.ResponseWriter, r *http.Request, key, fallback string) (string, bool) {
	value, err := s.Store.GetConfig(r.Context(), key, fallback)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return "", false
	}
	return value, true
}

func (s *Server) saveConfig(w http.ResponseWriter, r *http.Request, key, value string) {
	if err := s.Store.SetConfig(r.Context(), key, value); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.writeData(w, nil)
}

func (s *Server) adminGetOpenRegisterConfig(w http.ResponseWriter, r *http.Request) {
	value, ok := s.configValue(w, r, "openreg", "true")
	if !ok {
		return
	}
	s.writeData(w, map[string]any{"openreg": value == "true"})
}

func (s *Server) adminSetOpenRegisterConfig(w http.ResponseWriter, r *http.Request) {
	var request struct {
		OpenReg bool `json:"openreg"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	s.saveConfig(w, r, "openreg", strconv.FormatBool(request.OpenReg))
}

func (s *Server) adminGetRegisterIntervalConfig(w http.ResponseWriter, r *http.Request) {
	value, ok := s.configValue(w, r, "reginterval", "1440")
	if !ok {
		return
	}
	interval, err := strconv.Atoi(value)
	if err != nil || interval < 0 {
		s.Logger.Warn("invalid persisted registration interval", "value", value)
		s.writeError(w, Unexpected)
		return
	}
	s.writeData(w, map[string]any{"reginterval": interval})
}

func (s *Server) adminSetRegisterIntervalConfig(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RegInterval uint `json:"reginterval"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	s.saveConfig(w, r, "reginterval", strconv.FormatUint(uint64(request.RegInterval), 10))
}

func (s *Server) adminGetAutoCleanUserConfig(w http.ResponseWriter, r *http.Request) {
	value, ok := s.configValue(w, r, "autoCleanUser", "false")
	if !ok {
		return
	}
	s.writeData(w, map[string]any{"autoCleanUser": value == "true"})
}

func (s *Server) adminSetAutoCleanUserConfig(w http.ResponseWriter, r *http.Request) {
	var request struct {
		AutoCleanUser bool `json:"autoCleanUser"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	s.saveConfig(w, r, "autoCleanUser", strconv.FormatBool(request.AutoCleanUser))
}

func (s *Server) adminGetInactiveUserThresholdConfig(w http.ResponseWriter, r *http.Request) {
	value, ok := s.configValue(w, r, "inactiveUserThreshold", "7")
	if !ok {
		return
	}
	threshold, err := strconv.Atoi(value)
	if err != nil || threshold <= 0 {
		s.Logger.Warn("invalid persisted inactive user threshold", "value", value)
		s.writeError(w, Unexpected)
		return
	}
	s.writeData(w, map[string]any{"inactiveUserThreshold": threshold})
}

func (s *Server) adminSetInactiveUserThresholdConfig(w http.ResponseWriter, r *http.Request) {
	var request struct {
		InactiveUserThreshold uint `json:"inactiveUserThreshold"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	if request.InactiveUserThreshold == 0 {
		s.writeError(w, InvalidInactiveUserThreshold)
		return
	}
	s.saveConfig(w, r, "inactiveUserThreshold", strconv.FormatUint(uint64(request.InactiveUserThreshold), 10))
}

func (s *Server) adminCleanInactiveUser(w http.ResponseWriter, r *http.Request) {
	if err := s.Runtime.CleanInactiveUsers(r.Context()); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.writeData(w, nil)
}
