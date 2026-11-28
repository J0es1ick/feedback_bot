package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"feedbackbot/internal/feedback"
	"feedbackbot/internal/local"
	"feedbackbot/internal/telegram"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	settings := local.Settings{Dir: "."}
	token, err := settings.Token()
	if err != nil {
		return err
	}
	recipient, err := settings.Recipient()
	if err != nil {
		return err
	}
	client := telegram.New(token)
	name, err := client.Username(ctx)
	if err != nil {
		return err
	}
	var pairKey string
	if recipient == 0 {
		var secret [24]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		pairKey = base64.RawURLEncoding.EncodeToString(secret[:])
		fmt.Printf("Для привязки откройте личную ссылку в Telegram с аккаунта получателя и нажмите «Старт». Сохраните ссылку в тайне.\nhttps://t.me/%s?start=%s\n\n", name, pairKey)
	}
	fmt.Printf("Ссылка для заказчиков после настройки: https://t.me/%s\nДля остановки нажмите Ctrl+C.\n", name)
	return client.Poll(ctx, feedback.New(client, settings, recipient, pairKey))
}
