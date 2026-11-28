package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"feedbackbot/internal/feedback"
	"feedbackbot/internal/local"
)

func TestOnboardingDeliveryAndPersistedRecipient(t *testing.T) {
	const (
		owner = 111
		user  = 222
	)
	// Each poll returns one update, like the production polling configuration.
	type incoming struct {
		id   int
		chat int
		kind string
		body map[string]any
	}
	command := func(text string) map[string]any {
		return map[string]any{"text": text, "entities": []any{map[string]any{"type": "bot_command", "offset": 0}}}
	}
	events := []incoming{
		{1, user, "private", command("/start")},
		{2, user, "private", command("/start guessed")},
		{3, -333, "group", command("/start local-secret")},
		{4, owner, "private", command("/start local-secret")},
		{5, user, "private", command("/start local-secret")},
		{6, owner, "private", map[string]any{"text": "owner message"}},
		{7, user, "private", map[string]any{"text": "отзыв"}},
		{8, user, "private", map[string]any{"photo": []any{map[string]any{"file_id": "f"}}, "caption": "скриншот"}},
		{9, user, "private", map[string]any{"document": map[string]any{"file_id": "d"}}},
		{10, user, "private", map[string]any{"text": "blocked"}},
	}
	var calls []string
	settings := local.Settings{Dir: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	next := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var args struct {
			Chat   int64  `json:"chat_id"`
			From   int64  `json:"from_chat_id"`
			ID     int64  `json:"message_id"`
			Offset int    `json:"offset"`
			Text   string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/getMe":
			fmt.Fprint(w, `{"ok":true,"result":{"username":"feedback_test_bot"}}`)
		case "/getUpdates":
			if next > 0 && args.Offset != events[next-1].id+1 {
				t.Errorf("offset %d after update %d", args.Offset, events[next-1].id)
			}
			if next == len(events) {
				cancel()
				return
			}
			e := events[next]
			next++
			e.body["message_id"] = e.id
			e.body["chat"] = map[string]any{"id": e.chat, "type": e.kind}
			e.body["from"] = map[string]any{"is_bot": false}
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{map[string]any{"update_id": e.id, "message": e.body}}})
		case "/forwardMessage":
			calls = append(calls, fmt.Sprintf("forward %d to %d from %d", args.ID, args.Chat, args.From))
			if args.ID == 10 {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"ok":false,"error_code":403}`)
				return
			}
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":900}}`)
		case "/sendMessage":
			words := strings.Fields(args.Text)
			calls = append(calls, fmt.Sprintf("notify %d %s", args.Chat, words[0]))
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":901}}`)
		default:
			t.Errorf("unexpected method %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	client := &Client{endpoint: server.URL + "/", http: server.Client()}
	if name, err := client.Username(ctx); err != nil || name != "feedback_test_bot" {
		t.Fatalf("getMe: %q, %v", name, err)
	}
	err := client.Poll(ctx, feedback.New(client, settings, 0, "local-secret"))
	server.Close()
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	gotOwner, err := (local.Settings{Dir: settings.Dir}).Recipient()
	if err != nil || gotOwner != owner {
		t.Fatalf("saved owner %d, error %v", gotOwner, err)
	}
	want := []string{
		"notify 222 Бот", "notify 222 Бот", "notify 111 Этот", "notify 222 Напишите", "notify 111 Этот",
		"forward 7 to 111 from 222", "notify 222 Спасибо!",
		"forward 8 to 111 from 222", "notify 222 Спасибо!",
		"forward 9 to 111 from 222", "notify 222 Спасибо!",
		"forward 10 to 111 from 222", "notify 222 Не",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls\ngot  %v\nwant %v", calls, want)
	}
}

func TestBlockedConfirmationAndRateLimit(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if len(calls) == 1 {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"ok":false,"error_code":429,"parameters":{"retry_after":1}}`)
			return
		}
		if r.URL.Path == "/forwardMessage" {
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":900}}`)
			return
		}
		w.WriteHeader(403)
		fmt.Fprint(w, `{"ok":false,"error_code":403}`)
	}))
	defer server.Close()
	client := &Client{endpoint: server.URL + "/", http: server.Client()}
	service := feedback.New(client, nil, 111, "")
	err := service.Handle(context.Background(), feedback.Message{Action: feedback.Submit, ChatID: 222, MessageID: 1})
	server.Close()
	want := []string{"/forwardMessage", "/forwardMessage", "/sendMessage"}
	if err != nil || !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls %v, error %v", calls, err)
	}
}
