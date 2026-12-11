package p2p

import (
	"testing"
	"time"
)

func TestDeleteExpiredSessions(t *testing.T) {
	s := testServer()
	now := time.Now()
	s.sessions["expired"] = &sessionRecord{ID:"expired", ExpiresAt:now.Add(-time.Second)}
	s.sessions["active"] = &sessionRecord{ID:"active", ExpiresAt:now.Add(time.Minute)}
	s.deleteExpiredSessions(now)
	if _, ok := s.sessions["expired"]; ok {
		t.Fatal("expired session was not removed")
	}
	if _, ok := s.sessions["active"]; !ok {
		t.Fatal("active session was removed")
	}
}
