package p2p

import ("time"; "context")

func (s *Server) deleteSession(id string) {
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
	if s.store != nil { _ = s.store.DeleteSession(context.Background(), id) }
}

func (s *Server) deleteExpiredSessions(now time.Time) {
	s.mu.Lock()
	var expired []string
	for id, session := range s.sessions {
		if !now.Before(session.ExpiresAt) { delete(s.sessions, id); expired=append(expired,id) }
	}
	s.mu.Unlock()
	if s.store != nil { _ = s.store.DeleteExpiredSessions(context.Background(), now); for _,id:=range expired { _ = s.store.DeleteSession(context.Background(),id) } }
}

// DeleteExpiredSessions removes sessions whose authorization window has elapsed.
func (s *Server) DeleteExpiredSessions(now time.Time) {
	s.deleteExpiredSessions(now)
}
