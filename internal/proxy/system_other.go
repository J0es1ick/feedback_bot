//go:build !windows

package proxy

func systemProxy() (Route, error) { return Route{}, nil }
