package proxy

import (
	"errors"
	"strings"
)

func windowsServer(server string) (Route, error) {
	var generic, https, socks string
	for _, entry := range strings.Split(server, ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			generic = name
			continue
		}
		switch strings.ToLower(name) {
		case "https":
			https = value
		case "socks":
			socks = value
		}
	}
	for _, option := range []struct{ value, scheme string }{{https, "http"}, {generic, "http"}, {socks, "socks5"}} {
		if option.value != "" {
			value := strings.TrimSpace(option.value)
			if !strings.Contains(value, "://") {
				value = option.scheme + "://" + value
			}
			r, err := Parse(value)
			if err != nil {
				return Route{}, errors.New("неверный адрес системного прокси Windows")
			}
			return r, nil
		}
	}
	return Route{}, nil
}
