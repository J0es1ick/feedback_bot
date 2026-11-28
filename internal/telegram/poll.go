package telegram

import (
	"context"
	"encoding/json"
	"strings"

	"feedbackbot/internal/feedback"
)

type update struct {
	ID      int64    `json:"update_id"`
	Message *message `json:"message"`
}

type message struct {
	ID   int64 `json:"message_id"`
	Chat struct {
		ID   int64
		Type string
	}
	From *struct {
		IsBot bool `json:"is_bot"`
	}
	Text     string
	Photo    []json.RawMessage
	Document json.RawMessage
	Entities []struct {
		Type   string
		Offset int
	}
}

func (m *message) input() (feedback.Message, bool) {
	if m == nil || m.Chat.Type != "private" || m.Chat.ID <= 0 || m.From == nil || m.From.IsBot {
		return feedback.Message{}, false
	}
	msg := feedback.Message{MessageID: m.ID, ChatID: m.Chat.ID, Action: feedback.Submit}
	if len(m.Entities) > 0 && m.Entities[0].Type == "bot_command" && m.Entities[0].Offset == 0 {
		fields := strings.Fields(m.Text)
		if len(fields) == 0 {
			return feedback.Message{}, false
		}
		command, _, _ := strings.Cut(fields[0], "@")
		msg.Action = feedback.Help
		if command == "/start" {
			msg.Action = feedback.Start
			if len(fields) == 2 {
				msg.Argument = fields[1]
			}
		}
	} else if m.Text == "" && len(m.Photo) == 0 && len(m.Document) == 0 {
		msg.Action = feedback.Unsupported
	}
	return msg, true
}

type Handler interface {
	Handle(context.Context, feedback.Message) error
}

func (c *Client) Poll(ctx context.Context, handler Handler) error {
	var offset int64
	for {
		var updates []update
		if err := c.call(ctx, "getUpdates", map[string]any{
			"offset": offset, "timeout": 25, "limit": 1, "allowed_updates": []string{"message"},
		}, &updates); err != nil {
			return err
		}
		// The successful poll confirmed the old offset, even when the queue is empty.
		offset = 0
		for _, u := range updates {
			if msg, ok := u.Message.input(); ok {
				if err := handler.Handle(ctx, msg); err != nil {
					return err
				}
			}
			offset = u.ID + 1
		}
	}
}
