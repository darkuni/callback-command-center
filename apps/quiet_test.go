package apps

import (
	"net"
	"testing"
	"time"
)

// A phone that accepts the connection and then says nothing must not hang the app.
func TestQuietPhone(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	old := signInLimit
	signInLimit = time.Second
	defer func() { signInLimit = old }()
	start := time.Now()
	_, err = Connect(l.Addr().String(), "x", "x", nil, nil)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
	t.Log(err)
}
