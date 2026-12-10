package middleware

import "testing"

func TestWebSocketProtocolToken(t *testing.T) {
	if got := webSocketProtocolToken("asterflow.v1, asterflow.jwt.aaa.bbb.ccc"); got != "aaa.bbb.ccc" {
		t.Fatalf("token=%q", got)
	}
	if got := webSocketProtocolToken("asterflow.v1"); got != "" {
		t.Fatalf("unexpected token=%q", got)
	}
}
