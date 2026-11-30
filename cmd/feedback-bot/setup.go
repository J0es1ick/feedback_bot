package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"feedbackbot/internal/mtproto"
	"feedbackbot/internal/proxy"
)

func replaceSetting(dir, name string, b []byte) error {
	f, err := os.CreateTemp(dir, ".setup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
func setupProxy(dir string) error {
	return configure(dir, os.Stdin, os.Stdout)
}
func configure(dir string, input io.Reader, out io.Writer) error {
	scan := bufio.NewScanner(input)
	read := func() (string, error) {
		if !scan.Scan() {
			return "", errors.New("ввод прерван")
		}
		return strings.TrimSpace(scan.Text()), nil
	}
	fmt.Fprintln(out, "Вставьте ссылку Telegram или URL HTTP/HTTPS/SOCKS5. Можно ввести несколько прокси по одному на строку. Пустая строка завершает список. auto включает системные настройки.")
	var lines []string
	needsAPI := false
	for {
		line, err := read()
		if err != nil {
			return err
		}
		if len(lines) == 0 && line == "auto" {
			err = os.Remove(filepath.Join(dir, "proxy.txt"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			fmt.Fprintln(out, "Включено автоматическое определение из окружения и настроек Windows.")
			return nil
		}
		if line == "" {
			break
		}
		r, err := proxy.Parse(line)
		if err != nil {
			return err
		}
		needsAPI = needsAPI || r.Kind == "mtproto"
		lines = append(lines, line)
		fmt.Fprintf(out, "Добавлен %s. Следующий прокси или Enter:\n", r.Kind)
	}
	if len(lines) == 0 {
		return errors.New("список пуст, настройки сохранены без изменений")
	}
	if needsAPI {
		if _, err := mtproto.CredentialsAt(dir); err != nil {
			fmt.Fprint(out, "API ID приложения с my.telegram.org: ")
			raw, err := read()
			if err != nil {
				return err
			}
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil {
				return errors.New("неверный API ID")
			}
			fmt.Fprint(out, "API hash: ")
			hash, err := read()
			if err != nil {
				return err
			}
			api := mtproto.Credentials{ID: int32(n), Hash: hash}
			if !api.Valid() {
				return errors.New("некорректные API ID или hash")
			}
			b, err := json.MarshalIndent(api, "", "  ")
			if err != nil {
				return err
			}
			if err = replaceSetting(dir, "telegram-api.json", b); err != nil {
				return err
			}
		}
	}
	if err := replaceSetting(dir, "proxy.txt", []byte(strings.Join(lines, "\n")+"\n")); err != nil {
		return err
	}
	fmt.Fprintln(out, "Настройки сохранены. Запущенный бот перечитает их автоматически.")
	return nil
}
