package mtproto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Windows x64 TDLib 1.8.71, built from tdlib/td f10611ee1f03f91ddae8185483a1ccfd3d664668.
const dllURL = "https://github.com/AlexXanderGrib/prebuilt-tdlib/releases/download/0.1.8.71-f10611e/tdjson-x64.dll"
const dllHash = "13671640557c05426d22f4486ef2aa4924205229fb454c0a782aedb1422ce5ba"
const dllBytes = 34487296

func verifyDLL(file *os.File) bool {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(file, dllBytes+1))
	return err == nil && n == dllBytes && hex.EncodeToString(h.Sum(nil)) == dllHash
}

func ensureDLL(ctx context.Context, dir string) (string, error) {
	path, err := filepath.Abs(filepath.Join(dir, "tdjson-x64.dll"))
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		if verifyDLL(f) {
			return path, nil
		}
		return "", errors.New("SHA-256 tdjson-x64.dll не совпадает с требуемой версией")
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	log.Print("Для MTProto загружается TDLib 1.8.71 (33 МиБ) с GitHub")
	req, err := http.NewRequestWithContext(ctx, "GET", dllURL, nil)
	if err != nil {
		return "", err
	}
	client := http.Client{Timeout: 2 * time.Minute}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("не удалось скачать tdjson-x64.dll. Скопируйте файл из ссылки в README рядом с ботом")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("загрузка tdjson-x64.dll: HTTP %d", res.StatusCode)
	}
	stage, err := os.CreateTemp(dir, ".tdlib-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	if n, err := io.Copy(stage, io.LimitReader(res.Body, dllBytes+1)); err != nil || n != dllBytes {
		return "", errors.New("загрузка TDLib не завершена")
	}
	if _, err = stage.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if !verifyDLL(stage) {
		return "", errors.New("неверная контрольная сумма загруженной TDLib")
	}
	if err = stage.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(stage.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

type functions struct{ create, send, receive, destroy, execute *syscall.Proc }

var library *functions
var loadLock sync.Mutex

func openWire(ctx context.Context, dir string) (wire, error) {
	loadLock.Lock()
	defer loadLock.Unlock()
	if library == nil {
		path, err := ensureDLL(ctx, dir)
		if err != nil {
			return nil, err
		}
		dll, err := syscall.LoadDLL(path)
		if err != nil {
			return nil, errors.New("не удалось загрузить tdjson-x64.dll или её зависимости")
		}
		f := new(functions)
		for n, p := range map[string]**syscall.Proc{"td_json_client_create": &f.create, "td_json_client_send": &f.send, "td_json_client_receive": &f.receive, "td_json_client_destroy": &f.destroy, "td_json_client_execute": &f.execute} {
			*p, err = dll.FindProc(n)
			if err != nil {
				dll.Release()
				return nil, errors.New("несовместимая версия TDLib")
			}
		}
		cmd, _ := syscall.BytePtrFromString(`{"@type":"setLogStream","log_stream":{"@type":"logStreamEmpty"}}`)
		f.execute.Call(0, uintptr(unsafe.Pointer(cmd)))
		library = f
	}
	handle, _, _ := library.create.Call()
	if handle == 0 {
		return nil, errors.New("TDLib не создала клиент")
	}
	return &native{library, handle}, nil
}

type native struct {
	f      *functions
	handle uintptr
}

func (n *native) Send(b []byte) {
	p := append(b, 0)
	n.f.send.Call(n.handle, uintptr(unsafe.Pointer(&p[0])))
	runtime.KeepAlive(p)
}
func (n *native) Receive() []byte {
	// TDLib owns this C string until the next receive/execute on the same thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	addr, _, _ := n.f.receive.Call(n.handle, uintptr(math.Float64bits(0.2)))
	if addr == 0 {
		return nil
	}
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	var size int
	for *(*byte)(unsafe.Add(ptr, size)) != 0 {
		size++
	}
	return append([]byte(nil), unsafe.Slice((*byte)(ptr), size)...)
}
func (n *native) Close() { n.f.destroy.Call(n.handle) }
