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

// Output and error output arrive from two goroutines; none may be lost.
func TestLockedBuffer(t *testing.T) {
	var b lockedBuffer
	done := make(chan bool)
	for g := 0; g < 2; g++ {
		go func() {
			for i := 0; i < 1000; i++ {
				b.Write([]byte("x"))
			}
			done <- true
		}()
	}
	<-done
	<-done
	if len(b.String()) != 2000 {
		t.Fatal(len(b.String()))
	}
}
