package mtproto

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"feedbackbot/internal/proxy"
)

// The release job supplies the pinned DLL. Only the loopback proxy sees this handshake.
func TestNativeProxyHandshake(t *testing.T) {
	dir := os.Getenv("TDLIB_TEST_DIR")
	if dir == "" {
		t.Skip("set TDLIB_TEST_DIR to the directory containing the release DLL")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	w, err := openWire(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	handshake := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			deadline, _ := ctx.Deadline()
			conn.SetReadDeadline(deadline)
			var data [1]byte
			_, err = conn.Read(data[:])
		}
		handshake <- err
		cancel()
	}()
	client := &Client{w: w}
	route := proxy.Route{Kind: "mtproto", Address: listener.Addr().String(), Secret: "0123456789abcdef0123456789abcdef"}
	_, loginErr := client.login(ctx, route, "12345:test", Credentials{12345, "0123456789abcdef0123456789abcdef"}, t.TempDir())
	select {
	case err := <-handshake:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("TDLib did not reach the local proxy: %v", loginErr)
	}
}
