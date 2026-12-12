package p2p

import (
	"context"
	"time"

	"github.com/coder/websocket"
)

const sessionCloseWriteTimeout = 2 * time.Second

// terminateSession notifies both peers before releasing the in-memory session.
// This is important on expiry: otherwise a gateway can continue sending media
// after the authorization token has expired.
func (s *Server) terminateSession(session *sessionRecord, reason string) {
	if session == nil {
		return
	}
	message := SignalMessage{
		Type:      "session.close",
		SessionID: session.ID,
		Payload:   map[string]string{"reason": reason},
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionCloseWriteTimeout)
	defer cancel()

	s.mu.RLock()
	device := s.online[session.DeviceID]
	s.mu.RUnlock()
	if device != nil {
		_ = device.write(ctx, message)
	}

	session.clientMu.RLock()
	client := session.Client
	session.clientMu.RUnlock()
	if client != nil {
		_ = client.write(ctx, message)
		_ = client.conn.Close(websocket.StatusNormalClosure, reason)
	}
}

func (s *Server) deleteSession(id string) {
	s.mu.Lock()
	session := s.sessions[id]
	delete(s.sessions, id)
	store := s.store
	s.mu.Unlock()

	s.terminateSession(session, "session closed")
	if store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = store.DeleteSession(ctx, id)
	}
}

func (s *Server) deleteExpiredSessions(now time.Time) {
	s.mu.Lock()
	expired := make([]*sessionRecord, 0)
	for id, session := range s.sessions {
		if !now.Before(session.ExpiresAt) {
			delete(s.sessions, id)
			expired = append(expired, session)
		}
	}
	store := s.store
	s.mu.Unlock()

	for _, session := range expired {
		s.terminateSession(session, "session authorization expired")
	}
	if store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = store.DeleteExpiredSessions(ctx, now)
	}
}

// DeleteExpiredSessions removes expired sessions and actively closes their peers.
func (s *Server) DeleteExpiredSessions(now time.Time) {
	s.deleteExpiredSessions(now)
}
