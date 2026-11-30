// Package telegram adapts Telegram's HTTP API and updates to the feedback use case.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"feedbackbot/internal/feedback"
	"feedbackbot/internal/proxy"
)

type Client struct {
	endpoint string
	http     *http.Client
	managed  bool
}

// Via fixes the route for the lifetime of one poller, including all outgoing messages.
func Via(token string, route proxy.Route) (*Client, error) {
	c := New(token)
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	if route.Kind != "direct" {
		u, err := url.Parse(route.Address)
		if err != nil {
			return nil, errors.New("неверный адрес прокси")
		}
		t.Proxy = http.ProxyURL(u)
	}
	c.http.Transport = t
	c.managed = true
	return c, nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

func New(token string) *Client {
	return &Client{
		endpoint: "https://api.telegram.org/bot" + token + "/",
		http:     &http.Client{Timeout: 45 * time.Second},
	}
}

type response struct {
	OK         bool            `json:"ok"`
	Code       int             `json:"error_code"`
	Result     json.RawMessage `json:"result"`
	Parameters struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// request returns only the API envelope and status. Transport errors can contain
// the request URL, which embeds the bot token, so raw errors must not be logged.
func (c *Client) request(ctx context.Context, method string, payload []byte) (response, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+method, bytes.NewReader(payload))
	if err != nil {
		return response{}, 0, errors.New("неверный адрес Telegram API")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return response{}, 0, errors.New("нет соединения с Telegram")
	}
	defer res.Body.Close()
	var reply response
	err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&reply)
	return reply, res.StatusCode, err
}

func (c *Client) call(ctx context.Context, method string, args any, result any) error {
	payload, err := json.Marshal(args)
	if err != nil {
		return err
	}
	backoff := time.Second
	for {
		reply, status, err := c.request(ctx, method, payload)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && status == http.StatusOK && reply.OK {
			if result == nil {
				return nil
			}
			return json.Unmarshal(reply.Result, result)
		}
		if reply.Code != 0 {
			status = reply.Code
		}
		if c.managed && (status == 0 || status == 407 || status == 502 || status == 503 || status == 504) {
			return proxy.ErrNetwork
		}
		switch status {
		case 401, 404:
			return errors.New("Telegram отклонил токен. Проверьте токен от @BotFather")
		case 409:
			return errors.New("конфликт получения обновлений. Остановите второй экземпляр бота или отключите действующий webhook")
		case 400, 403:
			if method == "forwardMessage" || method == "sendMessage" {
				log.Printf("Telegram отклонил %s (HTTP %d)", method, status)
				return fmt.Errorf("%w (HTTP %d)", feedback.ErrUnavailable, status)
			}
		}
		if status >= 400 && status < 500 && status != 429 && status != 408 {
			return fmt.Errorf("Telegram отклонил %s (HTTP %d)", method, status)
		}
		wait := backoff
		if retry := time.Duration(reply.Parameters.RetryAfter) * time.Second; retry > wait {
			wait = retry
		}
		log.Printf("Telegram временно недоступен для %s (HTTP %d). Повтор через %s", method, status, wait)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (c *Client) Username(ctx context.Context) (string, error) {
	var bot struct{ Username string }
	if err := c.call(ctx, "getMe", struct{}{}, &bot); err != nil {
		return "", err
	}
	if bot.Username == "" {
		return "", errors.New("Telegram не вернул имя бота")
	}
	return bot.Username, nil
}

func (c *Client) Forward(ctx context.Context, recipient int64, msg feedback.Message) error {
	return c.call(ctx, "forwardMessage", map[string]int64{
		"chat_id": recipient, "from_chat_id": msg.ChatID, "message_id": msg.MessageID,
	}, nil)
}

func (c *Client) Notify(ctx context.Context, chatID int64, text string) error {
	return c.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": text}, nil)
}
