// Package api implements Cacao's HTTP API and static WebUI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rock339/cacao-go/internal/candy"
	"github.com/rock339/cacao-go/internal/geoip"
	"github.com/rock339/cacao-go/internal/store"
)

// API status codes. The numeric values are part of the WebUI contract.
const (
	Success int = iota
	Unexpected
	NotLoggedIn
	InvalidRequest
	InvalidUsername
	InvalidPassword
	RegisterTooOften
	UsernameAlreadyTaken
	IncorrectUsernameOrPassword
	NetworkAlreadyExists
	NetworkNotExists
	PermissionDenied
	RegistrationDisabled
	InvalidNetworkName
	InvalidDhcp
	UserNotExists
	CannotDeleteAdmin
	InvalidIPAddress
	RouteNotExists
	DeviceNotExists
	CannotDeleteOnlineDevice
	InvalidInactiveUserThreshold
	GeoDBUpdateBusy
	GeoDBUpdateFailed
	DeviceIPConflict
	TooManyRequests
)

var statusMessage = map[int]string{
	DeviceIPConflict:             "device ip already in use",
	GeoDBUpdateBusy:              "database update already in progress",
	GeoDBUpdateFailed:            "database update failed",
	Success:                      "success",
	Unexpected:                   "unexpected",
	NotLoggedIn:                  "not logged in",
	InvalidRequest:               "invalid request",
	InvalidUsername:              "invalid username",
	InvalidPassword:              "invalid password",
	RegisterTooOften:             "register too often",
	UsernameAlreadyTaken:         "username already taken",
	IncorrectUsernameOrPassword:  "incorrect username or password",
	NetworkAlreadyExists:         "network already exists",
	NetworkNotExists:             "network not exist",
	PermissionDenied:             "permission denied",
	RegistrationDisabled:         "registration disabled",
	InvalidNetworkName:           "invalid network name",
	InvalidDhcp:                  "invalid dhcp",
	UserNotExists:                "user not exists",
	CannotDeleteAdmin:            "cannot delete admin",
	InvalidIPAddress:             "invalid ip address",
	RouteNotExists:               "route not exists",
	DeviceNotExists:              "device not exists",
	CannotDeleteOnlineDevice:     "cannot delete online device",
	InvalidInactiveUserThreshold: "invalid inactive user threshold",
	TooManyRequests:              "too many requests",
}

// Server wires the HTTP API to the store, runtime and geographic databases.
type Server struct {
	Store      *store.Store
	Runtime    *candy.Runtime
	Geo        *geoip.Manager
	Logger     *slog.Logger
	TrustProxy bool
	// TrustedHosts lists extra Host values accepted in Origin checks, for
	// reverse proxy deployments that rewrite the Host header.
	TrustedHosts []string
	Secure       bool
	Web          http.Handler

	loginLimiter    *attemptLimiter
	registerLimiter *attemptLimiter
}

type response struct {
	Status int    `json:"status"`
	Msg    string `json:"msg"`
	Data   any    `json:"data"`
}

func (s *Server) writeJSON(w http.ResponseWriter, code int, message string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response{Status: code, Msg: message, Data: data})
}

func (s *Server) writeError(w http.ResponseWriter, code int) {
	s.writeJSON(w, code, statusMessage[code], nil)
}

func (s *Server) writeData(w http.ResponseWriter, data any) {
	s.writeJSON(w, Success, statusMessage[Success], data)
}

// Handler returns the complete HTTP handler including middleware.
func (s *Server) Handler() http.Handler {
	if s.loginLimiter == nil {
		s.loginLimiter = newAttemptLimiter(20, time.Minute)
	}
	if s.registerLimiter == nil {
		s.registerLimiter = newAttemptLimiter(10, time.Minute)
	}
	mux := http.NewServeMux()
	s.routes(mux)
	mux.HandleFunc("/", s.handleRoot)
	return s.recoverPanics(s.securityHeaders(s.withRequest(s.authenticate(s.adminOnly(mux)))))
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/admin/showUsers", s.adminShowUsers)
	mux.HandleFunc("POST /api/admin/addUser", s.adminAddUser)
	mux.HandleFunc("POST /api/admin/deleteUser", s.adminDeleteUser)
	mux.HandleFunc("POST /api/admin/updateUserPassword", s.adminUpdateUserPassword)
	mux.HandleFunc("POST /api/admin/getOpenRegisterConfig", s.adminGetOpenRegisterConfig)
	mux.HandleFunc("POST /api/admin/setOpenRegisterConfig", s.adminSetOpenRegisterConfig)
	mux.HandleFunc("POST /api/admin/getRegisterIntervalConfig", s.adminGetRegisterIntervalConfig)
	mux.HandleFunc("POST /api/admin/setRegisterIntervalConfig", s.adminSetRegisterIntervalConfig)
	mux.HandleFunc("POST /api/admin/getAutoCleanUserConfig", s.adminGetAutoCleanUserConfig)
	mux.HandleFunc("POST /api/admin/setAutoCleanUserConfig", s.adminSetAutoCleanUserConfig)
	mux.HandleFunc("POST /api/admin/getInactiveUserThresholdConfig", s.adminGetInactiveUserThresholdConfig)
	mux.HandleFunc("POST /api/admin/setInactiveUserThresholdConfig", s.adminSetInactiveUserThresholdConfig)
	mux.HandleFunc("POST /api/admin/cleanInactiveUser", s.adminCleanInactiveUser)
	mux.HandleFunc("POST /api/admin/getGeoDBConfig", s.adminGetGeoDBConfig)
	mux.HandleFunc("POST /api/admin/setGeoDBConfig", s.adminSetGeoDBConfig)
	mux.HandleFunc("POST /api/admin/updateGeoDB", s.adminUpdateGeoDB)

	mux.HandleFunc("POST /api/user/info", s.userInfo)
	mux.HandleFunc("POST /api/user/statistics", s.userStatistics)
	mux.HandleFunc("POST /api/user/register", s.userRegister)
	mux.HandleFunc("POST /api/user/login", s.userLogin)
	mux.HandleFunc("POST /api/user/changePassword", s.changePassword)
	mux.HandleFunc("POST /api/user/logout", s.userLogout)

	mux.HandleFunc("POST /api/net/show", s.netShow)
	mux.HandleFunc("POST /api/net/insert", s.netInsert)
	mux.HandleFunc("POST /api/net/edit", s.netEdit)
	mux.HandleFunc("POST /api/net/delete", s.netDelete)

	mux.HandleFunc("POST /api/device/show", s.deviceShow)
	mux.HandleFunc("POST /api/device/update", s.deviceUpdate)
	mux.HandleFunc("POST /api/device/delete", s.deviceDelete)

	mux.HandleFunc("POST /api/route/show", s.routeShow)
	mux.HandleFunc("POST /api/route/insert", s.routeInsert)
	mux.HandleFunc("POST /api/route/delete", s.routeDelete)
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		s.Runtime.ServeWS(w, r)
		return
	}
	if s.Web == nil {
		http.NotFound(w, r)
		return
	}
	s.Web.ServeHTTP(w, r)
}

type userContextKey struct{}

func userFrom(r *http.Request) *store.User {
	user, _ := r.Context().Value(userContextKey{}).(*store.User)
	return user
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !strings.HasPrefix(path, "/api/") || path == "/api/user/login" || path == "/api/user/register" {
			next.ServeHTTP(w, r)
			return
		}
		idCookie, errID := r.Cookie("id")
		tokenCookie, errToken := r.Cookie("token")
		if errID != nil || errToken != nil || idCookie.Value == "" || tokenCookie.Value == "" {
			s.writeError(w, NotLoggedIn)
			return
		}
		id, err := strconv.ParseInt(idCookie.Value, 10, 64)
		if err != nil {
			s.writeError(w, NotLoggedIn)
			return
		}
		user, err := s.Store.Authenticate(r.Context(), id, tokenCookie.Value)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrAmbiguousData) {
				s.writeError(w, NotLoggedIn)
			} else {
				s.Logger.Warn("authenticate request", "error", err)
				s.writeError(w, Unexpected)
			}
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey{}, &user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !strings.HasPrefix(path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		user := userFrom(r)
		if user == nil {
			next.ServeHTTP(w, r)
			return
		}
		switch {
		case strings.HasPrefix(path, "/api/admin/"):
			if user.Role != "admin" {
				s.writeError(w, PermissionDenied)
				return
			}
		case path == "/api/user/info" || path == "/api/user/logout":
		case user.Role == "normal":
		default:
			s.writeError(w, PermissionDenied)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if origin := r.Header.Get("Origin"); origin != "" && !candy.OriginAllowed(r, s.TrustProxy, s.TrustedHosts) {
			s.Logger.Warn("reject cross-origin API request", "origin", origin, "host", r.Host)
			s.writeError(w, PermissionDenied)
			return
		}
		timeout := 10 * time.Second
		writeTimeout := 30 * time.Second
		if r.URL.Path == "/api/admin/updateGeoDB" {
			timeout = 5 * time.Minute
			writeTimeout = 6 * time.Minute
		}
		// Bound response writes per request. A global WriteTimeout would cut off
		// the five-minute GeoDB download handler.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeTimeout))
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if s.Secure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if value := recover(); value != nil {
				s.Logger.Error("panic while serving request", "path", r.URL.Path, "panic", value)
				if strings.HasPrefix(r.URL.Path, "/api/") {
					s.writeError(w, Unexpected)
				} else {
					http.Error(w, "internal server error", http.StatusInternalServerError)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// bindJSON decodes a JSON request body. It intentionally ignores unknown fields:
// the original WebUI sends extra fields to some handlers.
func bindJSON(r *http.Request, target any) bool {
	decoder := json.NewDecoder(r.Body)
	return decoder.Decode(target) == nil
}

func (s *Server) clientIP(r *http.Request) string {
	ip := candy.ClientIP(r, s.TrustProxy)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// writeStoreError maps store errors to the original API status codes.
func (s *Server) writeStoreError(w http.ResponseWriter, err error, missing int) {
	switch {
	case err == nil:
		return
	case errors.Is(err, store.ErrInvalidDeviceIP):
		s.writeError(w, InvalidIPAddress)
	case errors.Is(err, store.ErrDeviceIPConflict):
		s.writeError(w, DeviceIPConflict)
	case errors.Is(err, store.ErrDeviceOnline):
		s.writeError(w, CannotDeleteOnlineDevice)
	case errors.Is(err, store.ErrNotFound):
		s.writeError(w, missing)
	case errors.Is(err, store.ErrUsernameTaken):
		s.writeError(w, UsernameAlreadyTaken)
	case errors.Is(err, store.ErrNetworkExists):
		s.writeError(w, NetworkAlreadyExists)
	case errors.Is(err, store.ErrRegistrationOff):
		s.writeError(w, RegistrationDisabled)
	case errors.Is(err, store.ErrRegisterTooOften):
		s.writeError(w, RegisterTooOften)
	case errors.Is(err, store.ErrCredentialsStale):
		s.writeError(w, NotLoggedIn)
	case errors.Is(err, store.ErrAmbiguousData):
		s.Logger.Warn("ambiguous database records", "error", err)
		s.writeError(w, Unexpected)
	default:
		s.Logger.Warn("database operation failed", "error", err)
		s.writeError(w, Unexpected)
	}
}

// attemptLimiter is a small fixed-window rate limiter keyed by client IP.
type attemptLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]*attemptEntry
}

type attemptEntry struct {
	count int
	reset time.Time
}

func newAttemptLimiter(limit int, window time.Duration) *attemptLimiter {
	return &attemptLimiter{limit: limit, window: window, entries: make(map[string]*attemptEntry)}
}

func (l *attemptLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) > 10000 {
		for k, entry := range l.entries {
			if now.After(entry.reset) {
				delete(l.entries, k)
			}
		}
	}
	entry, ok := l.entries[key]
	if !ok || now.After(entry.reset) {
		l.entries[key] = &attemptEntry{count: 1, reset: now.Add(l.window)}
		return true
	}
	if entry.count >= l.limit {
		return false
	}
	entry.count++
	return true
}

func (l *attemptLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

func (s *Server) setSessionCookie(w http.ResponseWriter, id int64, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "id",
		Value:    strconv.FormatInt(id, 10),
		Path:     "/",
		MaxAge:   86400,
		HttpOnly: true,
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "token",
		Value:    token,
		Path:     "/",
		MaxAge:   86400,
		HttpOnly: true,
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	for _, name := range []string{"id", "token"} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   s.Secure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}
