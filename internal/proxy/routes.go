package proxy

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Route struct {
	Kind    string
	Address string
	Secret  string
}

var ErrNetwork = errors.New("нет соединения через выбранный маршрут")
var invalid = errors.New("неверный адрес прокси")

func Parse(value string) (Route, error) {
	value = strings.TrimSpace(value)
	if value == "direct" {
		return Route{Kind: "direct"}, nil
	}
	if strings.HasPrefix(value, "t.me/") {
		value = "https://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.Fragment != "" {
		return Route{}, invalid
	}
	var kind, host, port, secret string
	var login *url.Userinfo
	share := u.Scheme == "tg" || ((u.Scheme == "https" || u.Scheme == "http") && strings.EqualFold(u.Host, "t.me"))
	if share {
		name := strings.TrimPrefix(u.Path, "/")
		if u.Scheme == "tg" {
			name = u.Host
		}
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return Route{}, invalid
		}
		host, port = query.Get("server"), query.Get("port")
		switch name {
		case "proxy":
			kind = "mtproto"
			secret = query.Get("secret")
		case "socks":
			kind = "socks5"
			if user := query.Get("user"); user != "" {
				login = url.UserPassword(user, query.Get("pass"))
			}
		default:
			return Route{}, invalid
		}
	} else {
		kind, host, port, login = u.Scheme, u.Hostname(), u.Port(), u.User
		if u.Path != "" && u.Path != "/" {
			return Route{}, invalid
		}
		switch kind {
		case "socks5", "socks5h":
			kind = "socks5"
		case "http", "https":
			if port == "" {
				port = "80"
				if kind == "https" {
					port = "443"
				}
			}
		case "mtproto":
			secret = u.Query().Get("secret")
		default:
			return Route{}, invalid
		}
		if u.RawQuery != "" && kind != "mtproto" {
			return Route{}, invalid
		}
	}
	n, err := strconv.Atoi(port)
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if err != nil || n < 1 || n > 65535 || host == "" || strings.ContainsAny(host, " \t\r\n/@?#\\") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return Route{}, invalid
	}
	hostport := net.JoinHostPort(host, strconv.Itoa(n))
	if kind == "mtproto" {
		b, err := hex.DecodeString(secret)
		if err != nil {
			b, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(secret, "="))
		}
		if err != nil || !(len(b) == 16 || len(b) == 17 && b[0] == 0xdd || len(b) > 17 && len(b) <= 272 && b[0] == 0xee) {
			return Route{}, errors.New("некорректный secret MTProto")
		}
		return Route{Kind: kind, Address: hostport, Secret: hex.EncodeToString(b)}, nil
	}
	addr := url.URL{Scheme: kind, Host: hostport, User: login}
	return Route{Kind: kind, Address: addr.String()}, nil
}

type Config struct {
	Source string
	Routes []Route
}

func FromText(data string) (Config, error) {
	cfg := Config{Source: "proxy.txt"}
	for i, line := range strings.Split(strings.TrimPrefix(data, "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		route, err := Parse(line)
		if err != nil {
			return Config{}, fmt.Errorf("proxy.txt, строка %d: %w", i+1, err)
		}
		seen := false
		for _, r := range cfg.Routes {
			if r == route {
				seen = true
				break
			}
		}
		if !seen {
			cfg.Routes = append(cfg.Routes, route)
		}
	}
	if len(cfg.Routes) == 0 {
		return Config{}, errors.New("proxy.txt пуст. Вставьте ссылку, адрес прокси или direct")
	}
	return cfg, nil
}

func Load(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, "proxy.txt"))
	if err == nil {
		return FromText(string(data))
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" {
		target, _ := url.Parse("https://api.telegram.org/")
		p, err := http.ProxyFromEnvironment(&http.Request{URL: target})
		if err != nil {
			return Config{}, errors.New("некорректный HTTPS_PROXY")
		}
		if p == nil {
			return Config{"NO_PROXY", []Route{{Kind: "direct"}}}, nil
		}
		r, err := Parse(p.String())
		if err != nil {
			return Config{}, errors.New("некорректный HTTPS_PROXY")
		}
		return Config{"HTTPS_PROXY", []Route{r}}, nil
	}
	r, err := systemProxy()
	if err != nil {
		return Config{}, err
	}
	if r.Kind != "" {
		return Config{"Windows", []Route{r}}, nil
	}
	return Config{"по умолчанию", []Route{{Kind: "direct"}}}, nil
}
