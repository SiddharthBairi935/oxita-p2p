package client

import "testing"

func TestWebsocketURLConvertsHTTPS(t *testing.T) {
	got, err := websocketURL("https://p2p.example.test/base", "/v1/ws")
	if err != nil { t.Fatal(err) }
	if got != "wss://p2p.example.test/base/v1/ws" { t.Fatalf("got %q", got) }
}
func TestWebsocketURLRejectsUnknownScheme(t *testing.T) {
	if _, err := websocketURL("ftp://p2p.example.test", "/v1/ws"); err == nil { t.Fatal("expected unsupported scheme error") }
}
