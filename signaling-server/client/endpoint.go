package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
)

type Endpoint struct {
	BaseURL string
	DeviceID string
	Token string
}

func (e Endpoint) Connect(ctx context.Context) (*websocket.Conn, *http.Response, error) {
	if e.DeviceID == "" || e.Token == "" {
		return nil, nil, fmt.Errorf("device ID and token are required")
	}
	u, err := websocketURL(e.BaseURL, "/v1/devices/"+url.PathEscape(e.DeviceID)+"/ws")
	if err != nil { return nil, nil, err }
	header := http.Header{}
	header.Set("Authorization", "Bearer "+e.Token)
	conn, response, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: header})
	if err != nil { return nil, response, err }
	conn.SetReadLimit(64 << 10)
	return conn, response, nil
}

func (e Endpoint) Send(ctx context.Context, conn *websocket.Conn, message SignalMessage) error {
	if message.Type == "" || message.SessionID == "" { return fmt.Errorf("message type and session ID are required") }
	return conn.Write(ctx, websocket.MessageText, marshal(message))
}

func websocketURL(base, path string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil { return "", err }
	switch u.Scheme {
	case "http": u.Scheme = "ws"
	case "https": u.Scheme = "wss"
	case "ws", "wss":
	default: return "", fmt.Errorf("unsupported signaling URL scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + path
	return u.String(), nil
}
