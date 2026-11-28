package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Settings struct{ Dir string }

var tokenFormat = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

func (s Settings) Token() (string, error) {
	token := strings.TrimSpace(os.Getenv("FEEDBACK_BOT_TOKEN"))
	if token == "" {
		data, err := os.ReadFile(filepath.Join(s.Dir, "bot.token"))
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("для первой настройки запустите start.cmd или сохраните токен от @BotFather в файле bot.token")
		}
		if err != nil {
			return "", err
		}
		token = strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	}
	if !tokenFormat.MatchString(token) {
		return "", errors.New("неверный формат токена. Проверьте bot.token или FEEDBACK_BOT_TOKEN")
	}
	return token, nil
}

type recipientConfig struct {
	ID int64 `json:"recipient_chat_id"`
}

func (s Settings) Recipient() (int64, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir, "recipient.json"))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var config recipientConfig
	if err := json.Unmarshal(data, &config); err != nil || config.ID <= 0 {
		return 0, fmt.Errorf("проверьте recipient.json: поле recipient_chat_id должно содержать положительный числовой ID личного чата")
	}
	return config.ID, nil
}

func (s Settings) SaveRecipient(id int64) error {
	data, err := json.MarshalIndent(recipientConfig{ID: id}, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Dir, ".recipient-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.Dir, "recipient.json"))
}
