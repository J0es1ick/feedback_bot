package proxy

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"
)

// Serve serializes sessions: a previous poller is stopped before its replacement starts.
func Serve(ctx context.Context, load func() (Config, error), run func(context.Context, Route) error) error {
	return supervise(ctx, load, run, 4*time.Second, 2*time.Second)
}

func supervise(ctx context.Context, load func() (Config, error), run func(context.Context, Route) error, refresh, retry time.Duration) error {
	ticker := time.NewTicker(refresh)
	defer ticker.Stop()
	var current Config
	var active <-chan error
	var stop context.CancelFunc
	var wake <-chan time.Time
	var lastProblem string
	var index int
	stopSession := func() {
		if active != nil {
			stop()
			<-active
			active = nil
		}
		wake = nil
	}
	defer stopSession()
	for {
		next, err := load()
		if err != nil {
			stopSession()
			current = Config{}
			if lastProblem != err.Error() {
				log.Printf("Настройки подключения: %v", err)
				lastProblem = err.Error()
			}
		} else {
			lastProblem = ""
			if current.Source != next.Source || !slices.Equal(current.Routes, next.Routes) {
				stopSession()
				index = 0
				current = next
			}
			if active == nil && wake == nil && len(current.Routes) > 0 {
				route := current.Routes[index]
				log.Printf("Подключение: %s, %s (%d/%d)", route.Kind, current.Source, index+1, len(current.Routes))
				active, stop = startSession(ctx, route, run)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case <-wake:
			wake = nil
		case err := <-active:
			stop()
			active = nil
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !errors.Is(err, ErrNetwork) {
				return err
			}
			log.Printf("Маршрут недоступен: %v", err)
			index = (index + 1) % len(current.Routes)
			wake = time.After(retry)
		}
	}
}

func startSession(ctx context.Context, route Route, run func(context.Context, Route) error) (<-chan error, context.CancelFunc) {
	child, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { defer cancel(); done <- run(child, route) }()
	return done, cancel
}
