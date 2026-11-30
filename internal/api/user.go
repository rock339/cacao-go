package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/rock339/cacao-go/internal/auth"
	"github.com/rock339/cacao-go/internal/candy"
	"github.com/rock339/cacao-go/internal/store"
)

func (s *Server) userLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.loginLimiter.allow(ip) {
		s.writeError(w, TooManyRequests)
		return
	}
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !bindJSON(r, &request) {
		s.writeError(w, InvalidRequest)
		return
	}
	user, err := s.Store.FindUserByName(r.Context(), request.Username)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, IncorrectUsernameOrPassword)
		} else {
			s.writeStoreError(w, err, IncorrectUsernameOrPassword)
		}
		return
	}
	ok, needsRehash := auth.VerifyPassword(user.Name, request.Password, user.Password)
	if !ok {
		s.writeError(w, IncorrectUsernameOrPassword)
		return
	}
	password := user.Password
	if needsRehash {
		// A legacy password longer than bcrypt's limit can still authenticate;
		// keep its legacy hash instead of locking the account out.
		if hashed, hashErr := auth.HashPassword(request.Password); hashErr == nil {
			password = hashed
		}
	}
	ipValue := user.IP
	if ipValue == "" {
		ipValue = ip
	}
	token := auth.NewToken()
	if err := s.Store.UpdateCredentials(r.Context(), user.ID, user.Password, user.Token, password, token, ipValue); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.loginLimiter.reset(ip)
	s.setSessionCookie(w, user.ID, token)
	s.writeData(w, map[string]any{"name": user.Name, "role": user.Role})
}

func (s *Server) userRegister(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.registerLimiter.allow(ip) {
		s.writeError(w, TooManyRequests)
		return
	}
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
		IP:       ip,
	}, store.Net{
		Name:      "@",
		Password:  auth.RandomString(8),
		DHCP:      "192.168.202.0/24",
		Broadcast: true,
	}, false)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	if network != nil {
		if err := s.Runtime.InsertNet(*network); err != nil {
			s.Logger.Error("register runtime network", "network", network.ID, "error", err)
		}
	}
	s.setSessionCookie(w, user.ID, user.Token)
	s.writeData(w, map[string]any{"name": user.Name, "role": user.Role})
}

func (s *Server) userInfo(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	s.writeData(w, map[string]any{
		"name":    user.Name,
		"role":    user.Role,
		"regtime": user.CreatedAt.Format(time.DateTime),
	})
}

func (s *Server) userStatistics(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	stats, err := s.Store.GetUserStats(r.Context(), user.ID)
	if err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.writeData(w, map[string]any{
		"netnum": stats.NetNum,
		"devnum": stats.DevNum,
		"rxsum":  stats.RX,
		"txsum":  stats.TX,
	})
}

func (s *Server) userLogout(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if user == nil {
		s.writeError(w, NotLoggedIn)
		return
	}
	token := auth.NewToken()
	if err := s.Store.UpdateCredentials(r.Context(), user.ID, user.Password, user.Token, user.Password, token, user.IP); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.Store.ForgetSession(token)
	s.clearSessionCookie(w)
	s.writeData(w, nil)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Old string `json:"old"`
		New string `json:"new"`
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
	ok, _ := auth.VerifyPassword(user.Name, request.Old, user.Password)
	if !ok {
		s.writeError(w, IncorrectUsernameOrPassword)
		return
	}
	if len(request.New) == 0 {
		s.writeError(w, InvalidPassword)
		return
	}
	password, err := auth.HashPassword(request.New)
	if err != nil {
		s.writeError(w, InvalidPassword)
		return
	}
	token := auth.NewToken()
	if err := s.Store.UpdateCredentials(r.Context(), user.ID, user.Password, user.Token, password, token, user.IP); err != nil {
		s.writeStoreError(w, err, Unexpected)
		return
	}
	s.setSessionCookie(w, user.ID, token)
	s.writeData(w, nil)
}
