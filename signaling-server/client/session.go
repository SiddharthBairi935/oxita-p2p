package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
)

type Sessions struct {
	BaseURL string
	Grant string
	HTTPClient *http.Client
}

func (s Sessions) Create(ctx context.Context) (Session, error) {
	var result Session
	endpoint, err := httpURL(s.BaseURL, "/v1/sessions")
	if err != nil { return result, err }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	if err != nil { return result, err }
	req.Header.Set("Authorization", "Bearer "+s.Grant)
	req.Header.Set("Content-Type", "application/json")
	client := s.HTTPClient
	if client == nil { client = http.DefaultClient }
	response, err := client.Do(req)
	if err != nil { return result, err }
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		return result, fmt.Errorf("create P2P session: server returned %s", response.Status)
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil { return result, err }
	if result.SessionID == "" || result.ClientToken == "" { return result, fmt.Errorf("signaling service returned an incomplete session") }
	return result, nil
}

func (s Sessions) Connect(ctx context.Context, session Session) (*websocket.Conn, *http.Response, error) {
	if session.SessionID == "" || session.ClientToken == "" { return nil, nil, fmt.Errorf("session ID and client token are required") }
	u, err := websocketURL(s.BaseURL, "/v1/sessions/"+url.PathEscape(session.SessionID)+"/ws")
	if err != nil { return nil, nil, err }
	header := http.Header{}
	header.Set("Authorization", "Bearer "+session.ClientToken)
	conn, response, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: header})
	if err != nil { return nil, response, err }
	conn.SetReadLimit(64 << 10)
	return conn, response, nil
}

func (s Sessions) Send(ctx context.Context, conn *websocket.Conn, message SignalMessage) error {
	if message.Type == "" || message.SessionID == "" { return fmt.Errorf("message type and session ID are required") }
	return conn.Write(ctx, websocket.MessageText, marshal(message))
}

func httpURL(base, path string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil { return "", err }
	if u.Scheme != "http" && u.Scheme != "https" { return "", fmt.Errorf("unsupported signaling URL scheme %q", u.Scheme) }
	u.Path = strings.TrimRight(u.Path, "/") + path
	return u.String(), nil
}
