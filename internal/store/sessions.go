package store

import (
	"sync"
	"time"
)

// SessionTTL matches the browser cookie lifetime. Tokens are opaque and are
// tracked in memory: after a process restart existing sessions must authenticate
// again. This avoids adding a schema column while still giving leaked tokens a
// bounded lifetime.
const SessionTTL = 24 * time.Hour

type tokenSessions struct {
	mu     sync.Mutex
	tokens map[string]time.Time
}

var loginSessions = &tokenSessions{tokens: make(map[string]time.Time)}

func (s *tokenSessions) remember(token string, now time.Time) {
	if token == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tokens) > 10000 {
		for key, expires := range s.tokens {
			if now.After(expires) {
				delete(s.tokens, key)
			}
		}
	}
	s.tokens[token] = now.Add(SessionTTL)
}

func (s *tokenSessions) forget(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	delete(s.tokens, token)
	s.mu.Unlock()
}

func (s *tokenSessions) valid(token string, now time.Time) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expires, ok := s.tokens[token]
	if !ok {
		return false
	}
	if now.After(expires) {
		delete(s.tokens, token)
		return false
	}
	return true
}

// RememberSession starts a new server-side session window for token.
func (s *Store) RememberSession(token string) {
	loginSessions.remember(token, time.Now())
}

// ForgetSession invalidates token immediately.
func (s *Store) ForgetSession(token string) {
	loginSessions.forget(token)
}
