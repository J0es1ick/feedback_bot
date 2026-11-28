// Package feedback owns the rules for accepting and delivering customer feedback.
package feedback

import (
	"context"
	"errors"
	"fmt"
)

type Action int

const (
	Submit Action = iota
	Start
	Help
	Unsupported
)

type Message struct {
	ChatID    int64
	MessageID int64
	Action    Action
	Argument  string
}

// ErrUnavailable indicates a definitive rejection of this delivery.
var ErrUnavailable = errors.New("получатель или сообщение недоступны")

type Messenger interface {
	Forward(ctx context.Context, recipient int64, message Message) error
	Notify(ctx context.Context, chatID int64, text string) error
}

type RecipientStore interface {
	SaveRecipient(id int64) error
}

type Service struct {
	messenger Messenger
	store     RecipientStore
	recipient int64
	pairKey   string
}

func New(m Messenger, store RecipientStore, recipient int64, pairKey string) *Service {
	return &Service{messenger: m, store: store, recipient: recipient, pairKey: pairKey}
}

const (
	prompt = "Напишите отзыв одним сообщением. Можно приложить фото или файл. Я перешлю сообщение получателю вместе с доступной в Telegram информацией об авторе."
	ready  = "Этот чат подключён для получения отзывов."
)

// Handle processes one message at a time in polling order.
func (s *Service) Handle(ctx context.Context, msg Message) error {
	if s.recipient == 0 {
		if msg.Action != Start || s.pairKey == "" || msg.Argument != s.pairKey {
			return s.notify(ctx, msg.ChatID, "Бот ещё настраивается. Пожалуйста, отправьте отзыв позже.")
		}
		if err := s.store.SaveRecipient(msg.ChatID); err != nil {
			return fmt.Errorf("сохранение получателя: %w", err)
		}
		s.recipient, s.pairKey = msg.ChatID, ""
		return s.notify(ctx, msg.ChatID, ready)
	}
	if msg.ChatID == s.recipient {
		return s.notify(ctx, msg.ChatID, ready)
	}
	switch msg.Action {
	case Start, Help:
		return s.notify(ctx, msg.ChatID, prompt)
	case Unsupported:
		return s.notify(ctx, msg.ChatID, "Пришлите текст, фотографию или файл с отзывом.")
	}
	if err := s.messenger.Forward(ctx, s.recipient, msg); err != nil {
		if errors.Is(err, ErrUnavailable) {
			return s.notify(ctx, msg.ChatID, "Не удалось передать отзыв. Попробуйте позже или напишите получателю напрямую.")
		}
		return err
	}
	return s.notify(ctx, msg.ChatID, "Спасибо! Ваш отзыв доставлен.")
}

func (s *Service) notify(ctx context.Context, chatID int64, text string) error {
	err := s.messenger.Notify(ctx, chatID, text)
	// A closed customer chat must not cause an already delivered review to be replayed.
	if errors.Is(err, ErrUnavailable) {
		return nil
	}
	return err
}
