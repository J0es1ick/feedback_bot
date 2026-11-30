// Package mtproto uses TDLib's JSON interface for Telegram-native proxy connections.
package mtproto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"feedbackbot/internal/feedback"
	"feedbackbot/internal/proxy"
)

type Credentials struct {
	ID   int32  `json:"api_id"`
	Hash string `json:"api_hash"`
}

func (a Credentials) Valid() bool {
	b, err := hex.DecodeString(a.Hash)
	return a.ID > 0 && err == nil && len(b) == 16
}
func CredentialsAt(dir string) (Credentials, error) {
	var a Credentials
	b, err := os.ReadFile(filepath.Join(dir, "telegram-api.json"))
	if err != nil || json.Unmarshal(b, &a) != nil || !a.Valid() {
		return a, errors.New("для MTProto запустите setup-proxy.cmd и укажите api_id и api_hash с my.telegram.org")
	}
	return a, nil
}

type wire interface {
	Send([]byte)
	Receive() []byte
	Close()
}
type object = map[string]any
type typed struct {
	Type string `json:"@type"`
}
type textContent struct {
	Text     string `json:"text"`
	Entities []struct {
		Offset int
		Type   typed
	} `json:"entities"`
}
type message struct {
	ID     int64
	Chat   int64 `json:"chat_id"`
	Out    bool  `json:"is_outgoing"`
	Sender struct {
		typed
		User int64 `json:"user_id"`
	} `json:"sender_id"`
	Content struct {
		typed
		Text textContent
	} `json:"content"`
	Sending *typed `json:"sending_state"`
}
type remoteError struct {
	Code    int
	Message string
}
type event struct {
	typed
	Extra     string `json:"@extra"`
	ID        int64
	Code      int
	Auth      typed `json:"authorization_state"`
	State     typed
	Message   json.RawMessage
	Sending   *typed `json:"sending_state"`
	Old       int64  `json:"old_message_id"`
	Error     remoteError
	Usernames struct {
		Active []string `json:"active_usernames"`
	}
	UserType typed `json:"type"`
	Messages []*message
}

type Client struct {
	w        wire
	queue    []message
	seq      uint64
	offline  time.Time
	sending  bool
	receipts map[[2]int64]remoteError
}

func Open(ctx context.Context, dir, token string, route proxy.Route) (*Client, string, error) {
	api, err := CredentialsAt(dir)
	if err != nil {
		return nil, "", err
	}
	w, err := openWire(ctx, dir)
	if err != nil {
		return nil, "", err
	}
	c := &Client{w: w, offline: time.Now()}
	// Separate bot tokens never share a Telegram authorization database.
	sum := sha256.Sum256([]byte(token))
	db, err := filepath.Abs(filepath.Join(dir, ".tdlib", hex.EncodeToString(sum[:12])))
	if err == nil {
		err = os.MkdirAll(db, 0700)
	}
	if err != nil {
		c.Close()
		return nil, "", err
	}
	name, err := c.login(ctx, route, token, api, db)
	if err != nil {
		c.Close()
		return nil, "", err
	}
	return c, name, nil
}
func (c *Client) Close() { c.w.Close() }
func (c *Client) send(id, method string, args object) {
	if args == nil {
		args = object{}
	}
	args["@type"] = method
	args["@extra"] = id
	// Only built-in JSON values are passed by this adapter.
	b, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	c.w.Send(b)
}

func (c *Client) login(ctx context.Context, r proxy.Route, token string, api Credentials, db string) (string, error) {
	host, port, err := net.SplitHostPort(r.Address)
	if err != nil {
		return "", errors.New("неверный адрес MTProto")
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return "", errors.New("неверный порт MTProto")
	}
	startup, stop := context.WithTimeout(ctx, 60*time.Second)
	defer stop()
	var ready, proxyOn, networkOn bool
	var configured, authenticating bool
	c.send("initial", "getAuthorizationState", nil)
	// A cached authorization can be ready before the selected proxy is connected.
	c.offline = time.Now()
	for !ready || !networkOn || !c.offline.IsZero() {
		e, err := c.next(startup)
		if err != nil {
			if startup.Err() == context.DeadlineExceeded {
				return "", proxy.ErrNetwork
			}
			return "", err
		}
		if e.Type == "error" {
			return "", fmt.Errorf("TDLib: настройка %s, код %d. Проверьте api_id, api_hash, токен и прокси", e.Extra, e.Code)
		}
		switch e.Extra {
		case "route":
			proxyOn = true
			c.send("online", "setNetworkType", object{"type": object{"@type": "networkTypeOther"}})
		case "online":
			networkOn = proxyOn
		}
		state := e.Auth.Type
		if e.Extra == "initial" {
			state = e.Type
		}
		switch state {
		case "authorizationStateWaitTdlibParameters":
			if configured {
				continue
			}
			configured = true
			// TDLib queues preauthentication requests and applies these in order at initialization.
			c.send("offline", "setNetworkType", object{"type": object{"@type": "networkTypeNone"}})
			c.send("route", "addProxy", object{"proxy": object{"@type": "proxy", "server": host, "port": n, "type": object{"@type": "proxyTypeMtproto", "secret": r.Secret}}, "enable": true})
			c.send("parameters", "setTdlibParameters", object{"api_id": api.ID, "api_hash": api.Hash, "database_directory": db, "files_directory": db, "use_chat_info_database": true, "system_language_code": "ru", "device_model": "Desktop", "application_version": "1.1"})
		case "authorizationStateWaitPhoneNumber":
			if authenticating {
				continue
			}
			authenticating = true
			c.send("bot", "checkAuthenticationBotToken", object{"token": token})
		case "authorizationStateReady":
			ready = true
		case "authorizationStateClosed":
			return "", proxy.ErrNetwork
		}
	}
	me, err := c.rpc(startup, "getMe", nil)
	if startup.Err() == context.DeadlineExceeded {
		return "", proxy.ErrNetwork
	}
	if err != nil {
		return "", err
	}
	if me.UserType.Type != "userTypeBot" || len(me.Usernames.Active) == 0 {
		return "", errors.New("TDLib не вернула имя бота")
	}
	return me.Usernames.Active[0], nil
}

// next records asynchronous events while the sequential use case awaits an RPC response.
func (c *Client) next(ctx context.Context) (event, error) {
	for {
		if err := ctx.Err(); err != nil {
			return event{}, err
		}
		if !c.offline.IsZero() && time.Since(c.offline) > 45*time.Second {
			return event{}, proxy.ErrNetwork
		}
		b := c.w.Receive()
		if len(b) == 0 {
			continue
		}
		var header struct {
			typed
			Extra string `json:"@extra"`
		}
		if err := json.Unmarshal(b, &header); err != nil {
			return event{}, errors.New("некорректный ответ TDLib")
		}
		if header.Extra == "" {
			switch header.Type {
			case "updateNewMessage", "updateAuthorizationState", "updateConnectionState", "updateMessageSendSucceeded", "updateMessageSendFailed":
			default:
				continue
			}
		}
		var e event
		if err := json.Unmarshal(b, &e); err != nil {
			return e, errors.New("некорректный JSON TDLib")
		}
		switch e.Type {
		case "updateConnectionState":
			if e.State.Type == "connectionStateReady" {
				c.offline = time.Time{}
			} else if c.offline.IsZero() {
				c.offline = time.Now()
			}
		case "updateNewMessage":
			var m message
			if err := json.Unmarshal(e.Message, &m); err != nil {
				return e, err
			}
			if !m.Out && m.Chat > 0 && m.Sender.Type == "messageSenderUser" && m.Sender.User == m.Chat {
				c.queue = append(c.queue, m)
			}
		case "updateMessageSendSucceeded", "updateMessageSendFailed":
			if c.sending {
				var m message
				if err := json.Unmarshal(e.Message, &m); err != nil {
					return e, err
				}
				c.receipts[[2]int64{m.Chat, e.Old}] = e.Error
			}
		}
		return e, nil
	}
}
func (c *Client) rpc(ctx context.Context, method string, args object) (event, error) {
	for {
		c.seq++
		id := strconv.FormatUint(c.seq, 10)
		c.send(id, method, args)
		wait, stop := context.WithTimeout(ctx, 60*time.Second)
		for {
			e, err := c.next(wait)
			if err != nil {
				stop()
				if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
					return e, proxy.ErrNetwork
				}
				return e, err
			}
			if e.Extra != id {
				continue
			}
			stop()
			if e.Type != "error" {
				return e, nil
			}
			if e.Code == 429 {
				var reason string
				_ = json.Unmarshal(e.Message, &reason)
				n, _ := strconv.Atoi(strings.TrimPrefix(reason, "Too Many Requests: retry after "))
				if n < 1 {
					n = 5
				}
				select {
				case <-ctx.Done():
					return e, ctx.Err()
				case <-time.After(time.Duration(n) * time.Second):
				}
				break
			}
			return e, asError(e.Code)
		}
	}
}
func asError(code int) error {
	if code == 400 || code == 403 || code == 404 {
		return fmt.Errorf("%w (TDLib %d)", feedback.ErrUnavailable, code)
	}
	if code == 500 || code == 502 || code == 503 || code == 504 {
		return proxy.ErrNetwork
	}
	return fmt.Errorf("TDLib вернула ошибку %d", code)
}
func (c *Client) Poll(ctx context.Context, h interface {
	Handle(context.Context, feedback.Message) error
}) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(c.queue) == 0 {
			if _, err := c.next(ctx); err != nil {
				return err
			}
			continue
		}
		m := c.queue[0]
		c.queue[0] = message{}
		c.queue = c.queue[1:]
		u, err := c.rpc(ctx, "getUser", object{"user_id": m.Sender.User})
		if err != nil {
			return err
		}
		if u.UserType.Type == "userTypeBot" {
			continue
		}
		item := feedback.Message{ChatID: m.Chat, MessageID: m.ID}
		switch m.Content.Type {
		case "messageText":
			t := m.Content.Text
			if len(t.Entities) > 0 && t.Entities[0].Offset == 0 && t.Entities[0].Type.Type == "textEntityTypeBotCommand" {
				item.Action = feedback.Help
				parts := strings.Fields(t.Text)
				if len(parts) > 0 && strings.SplitN(parts[0], "@", 2)[0] == "/start" {
					item.Action = feedback.Start
					if len(parts) == 2 {
						item.Argument = parts[1]
					}
				}
			}
		case "messagePhoto", "messageDocument":
		default:
			item.Action = feedback.Unsupported
		}
		if err := h.Handle(ctx, item); err != nil {
			return err
		}
	}
}

func (c *Client) deliver(ctx context.Context, method string, args object) error {
	c.sending = true
	c.receipts = make(map[[2]int64]remoteError)
	defer func() { c.sending = false; c.receipts = nil }()
	e, err := c.rpc(ctx, method, args)
	if err != nil {
		return err
	}
	var m *message
	if method == "forwardMessages" {
		if len(e.Messages) == 1 {
			m = e.Messages[0]
		}
	} else {
		// sendMessage returns the message itself, not a nested message.
		m = &message{ID: e.ID, Chat: args["chat_id"].(int64)}
		// The temporary ID is resolved by updateMessageSendSucceeded/Failed.
		if e.Type == "message" {
			m.Sending = e.Sending
		} else {
			m = nil
		}
	}
	if m == nil || m.ID == 0 {
		return feedback.ErrUnavailable
	}
	if m.Sending == nil {
		return nil
	}
	wait, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	for {
		if receipt, ok := c.receipts[[2]int64{m.Chat, m.ID}]; ok {
			if receipt.Code != 0 {
				return asError(receipt.Code)
			}
			return nil
		}
		if _, err := c.next(wait); err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return proxy.ErrNetwork
			}
			return err
		}
	}
}
func (c *Client) Forward(ctx context.Context, id int64, m feedback.Message) error {
	if _, err := c.rpc(ctx, "createPrivateChat", object{"user_id": id, "force": false}); err != nil {
		return err
	}
	return c.deliver(ctx, "forwardMessages", object{"chat_id": id, "from_chat_id": m.ChatID, "message_ids": []int64{m.MessageID}})
}
func (c *Client) Notify(ctx context.Context, id int64, text string) error {
	return c.deliver(ctx, "sendMessage", object{"chat_id": id, "input_message_content": object{"@type": "inputMessageText", "text": object{"@type": "formattedText", "text": text}}})
}
