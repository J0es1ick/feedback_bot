//go:build !windows || !amd64

package mtproto

import (
	"context"
	"errors"
)

func openWire(context.Context, string) (wire, error) {
	return nil, errors.New("режим MTProto в этой сборке доступен на Windows x64")
}
