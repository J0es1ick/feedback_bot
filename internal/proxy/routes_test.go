package proxy

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestLinksAndWindowsSettings(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	cases := []struct{ input, kind, addr string }{
		{"https://t.me/proxy?server=example.org&port=443&secret=" + secret, "mtproto", "example.org:443"},
		{"tg://socks?server=127.0.0.1&port=1080&user=a&pass=b", "socks5", "socks5://a:b@127.0.0.1:1080"},
		{"https://localhost", "https", "https://localhost:443"},
		{"socks5h://[::1]:1080", "socks5", "socks5://[::1]:1080"},
	}
	for _, v := range cases {
		r, err := Parse(v.input)
		if err != nil || r.Kind != v.kind || r.Address != v.addr {
			t.Fatalf("%v %v", r.Kind, err)
		}
	}
	for _, v := range []string{"127.0.0.1:1080", "tg://proxy?server=x&port=443&secret=bad", "http://127.0.0.1:80000", "https://t.me/socks?port=10"} {
		if _, err := Parse(v); err == nil {
			t.Fatal("invalid accepted")
		}
	}
	r, err := windowsServer("http=other:81;https=proxy.example:8080;socks=sock:1080")
	if err != nil || r.Address != "http://proxy.example:8080" {
		t.Fatalf("system setting %v", err)
	}
	cfg, err := FromText("# backup\r\nhttps://localhost\r\nhttps://localhost\r\ndirect")
	if err != nil || len(cfg.Routes) != 2 {
		t.Fatal("config or duplicate")
	}
}

func TestFailoverAndLiveReload(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	cfg := Config{"file", []Route{{Kind: "socks5"}, {Kind: "mtproto"}}}
	var mu sync.Mutex
	load := func() (Config, error) { mu.Lock(); defer mu.Unlock(); return cfg, nil }
	starts := make(chan string, 8)
	done := make(chan error, 1)
	run := func(ctx context.Context, r Route) error {
		starts <- r.Kind
		if r.Kind == "socks5" {
			return ErrNetwork
		}
		<-ctx.Done()
		return ctx.Err()
	}
	go func() { done <- supervise(ctx, load, run, 5*time.Millisecond, time.Millisecond) }()
	want := func(kind string) {
		t.Helper()
		select {
		case s := <-starts:
			if s != kind {
				t.Fatalf("%s, want %s", s, kind)
			}
		case <-ctx.Done():
			t.Fatal("timeout")
		}
	}
	want("socks5")
	want("mtproto")
	mu.Lock()
	cfg = Config{"file", []Route{{Kind: "http"}}}
	mu.Unlock()
	want("http")
	stop()
	if e := <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
