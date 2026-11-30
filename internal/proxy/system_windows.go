package proxy

import (
	"errors"
	"path"
	"strings"
	"syscall"
	"unsafe"
)

// Read the current user's manual Internet Settings on every reload.
func systemProxy() (Route, error) {
	keyName, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyName, 0, syscall.KEY_QUERY_VALUE, &key); err != nil {
		if err == syscall.ERROR_FILE_NOT_FOUND {
			return Route{}, nil
		}
		return Route{}, err
	}
	defer syscall.RegCloseKey(key)
	get := func(name string, out *byte, size *uint32) error {
		n, _ := syscall.UTF16PtrFromString(name)
		return syscall.RegQueryValueEx(key, n, nil, nil, out, size)
	}
	var enabled uint32
	size := uint32(4)
	err := get("ProxyEnable", (*byte)(unsafe.Pointer(&enabled)), &size)
	if err == syscall.ERROR_FILE_NOT_FOUND {
		return Route{}, nil
	}
	if err != nil {
		return Route{}, err
	}
	if enabled == 0 {
		return Route{}, nil
	}
	read := func(name string) (string, error) {
		var n uint32
		if err := get(name, nil, &n); err != nil {
			return "", err
		}
		if n > 131072 || n%2 != 0 {
			return "", errors.New("неверная длина настроек прокси Windows")
		}
		buf := make([]uint16, n/2+1)
		if err := get(name, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
			return "", err
		}
		return syscall.UTF16ToString(buf), nil
	}
	bypass, err := read("ProxyOverride")
	if err != nil && err != syscall.ERROR_FILE_NOT_FOUND {
		return Route{}, err
	}
	for _, pattern := range strings.Split(strings.ToLower(bypass), ";") {
		match, _ := path.Match(strings.TrimSpace(pattern), "api.telegram.org")
		if match {
			return Route{Kind: "direct"}, nil
		}
	}
	server, err := read("ProxyServer")
	if err != nil {
		return Route{}, err
	}
	return windowsServer(server)
}
