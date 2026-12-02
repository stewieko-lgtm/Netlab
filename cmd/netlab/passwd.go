package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/stewieko-lgtm/netlab/internal/config"
)

const (
	minPasswordLen = 8
	maxPasswordLen = 72 // bcrypt sınırı
)

// readPassword terminalde (echo kapalı, iki kez) ya da stdin'den tek satır okur.
func readPassword(in *os.File, stdout io.Writer) (string, error) {
	if term.IsTerminal(int(in.Fd())) {
		fmt.Fprint(stdout, "Yeni parola: ")
		p1, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		fmt.Fprint(stdout, "Parola (tekrar): ")
		p2, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		if string(p1) != string(p2) {
			return "", errors.New("parolalar eşleşmiyor")
		}
		return string(p1), nil
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", errors.New("stdin'den parola okunamadı")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func cmdPasswd(args []string, in *os.File, stdout, stderr io.Writer) int {
	fs, path := commonFlags("passwd", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	pw, err := readPassword(in, stdout)
	if err != nil {
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	}
	if len(pw) < minPasswordLen {
		fmt.Fprintf(stderr, "Hata: parola en az %d karakter olmalı.\n", minPasswordLen)
		return 1
	}
	if len(pw) > maxPasswordLen {
		fmt.Fprintf(stderr, "Hata: parola en fazla %d bayt olabilir.\n", maxPasswordLen)
		return 1
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	}
	cfg, err := config.Load(*path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	}
	cfg.PasswordHash = string(hash)
	// Parola değişince eski oturumlar geçersiz olsun diye gizli anahtar yenilenir.
	if cfg.SessionSecret, err = config.NewSecret(); err != nil {
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	}
	if err := config.Save(*path, cfg); err != nil {
		if errors.Is(err, os.ErrPermission) {
			fmt.Fprintf(stderr, "Hata: %s yazılamadı (yetki yok); root olarak çalıştırın: sudo netlab passwd\n", *path)
		} else {
			fmt.Fprintln(stderr, "Hata:", err)
		}
		return 1
	}
	fmt.Fprintf(stdout, "Parola kaydedildi (%s).\n", *path)
	return 0
}
