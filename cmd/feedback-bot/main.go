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
	"slices"
	"syscall"

	"feedbackbot/internal/feedback"
	"feedbackbot/internal/local"
	"feedbackbot/internal/mtproto"
	"feedbackbot/internal/proxy"
	"feedbackbot/internal/telegram"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-setup-proxy" {
		if err := setupProxy("."); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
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
	var pairKey string
	if recipient == 0 {
		var secret [24]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		pairKey = base64.RawURLEncoding.EncodeToString(secret[:])
	}
	var announced bool
	load := func() (proxy.Config, error) { return proxy.Load(settings.Dir) }
	return proxy.Serve(ctx, load, func(ctx context.Context, r proxy.Route) error {
		var messenger feedback.Messenger
		var poll func(context.Context, telegram.Handler) error
		var name string
		if r.Kind == "mtproto" {
			client, username, err := mtproto.Open(ctx, settings.Dir, token, r)
			if err != nil {
				cfg, _ := load()
				if len(cfg.Routes) > 1 && slices.Contains(cfg.Routes, r) && !errors.Is(err, context.Canceled) {
					return fmt.Errorf("%w: %v", proxy.ErrNetwork, err)
				}
				return err
			}
			defer client.Close()
			name, messenger = username, client
			poll = func(ctx context.Context, h telegram.Handler) error { return client.Poll(ctx, h) }
		} else {
			client, err := telegram.Via(token, r)
			if err != nil {
				return err
			}
			defer client.Close()
			name, err = client.Username(ctx)
			if err != nil {
				return err
			}
			messenger, poll = client, client.Poll
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		recipient, err := settings.Recipient()
		if err != nil {
			return err
		}
		if !announced {
			if recipient == 0 {
				fmt.Printf("Для привязки откройте личную ссылку с аккаунта получателя и нажмите «Старт».\nhttps://t.me/%s?start=%s\n\n", name, pairKey)
			}
			fmt.Printf("Ссылка для заказчиков: https://t.me/%s\nДля остановки нажмите Ctrl+C.\n", name)
			announced = true
		}
		log.Printf("Бот подключён (%s)", r.Kind)
		return poll(ctx, feedback.New(messenger, settings, recipient, pairKey))
	})
}
