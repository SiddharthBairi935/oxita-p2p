package p2p

import "time"

func (s *Server) deleteSession(id string) {
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
}

func (s *Server) deleteExpiredSessions(now time.Time) {
	s.mu.Lock()
	for id, session := range s.sessions {
		if !now.Before(session.ExpiresAt) {
			delete(s.sessions, id)
		}
	}
	s.mu.Unlock()
}

// DeleteExpiredSessions removes sessions whose authorization window has elapsed.
func (s *Server) DeleteExpiredSessions(now time.Time) {
	s.deleteExpiredSessions(now)
}
