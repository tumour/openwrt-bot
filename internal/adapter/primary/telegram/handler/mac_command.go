package handler

import (
	"context"
	"fmt"

	tele "gopkg.in/telebot.v4"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/middleware"
	"github.com/tumour/openwrt-bot/internal/domain"
)

// macCommand — каркас команд вида /<name> <mac>: аргумент → value object →
// use case → presenter. Паритет macAction в httpapi: команды различаются только
// use case'ом и текстами, поэтому разбор, таймаут и контракт ошибок живут здесь.
type macCommand struct {
	name string // команда без «/»: ban, vpnoff, …
	// fail — ответ юзеру при ошибке use case: без технических деталей,
	// полная ошибка уходит наверх в лог (контракт ошибок — handler.go).
	fail string
	exec func(ctx context.Context, mac domain.MAC) error
	done func(mac domain.MAC) string // HTML-ответ об успехе
}

func (m macCommand) handle(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return answer(c, "использование: <code>/"+m.name+" aa:bb:cc:dd:ee:ff</code>", tele.ModeHTML)
	}

	mac, err := domain.NewMAC(args[0])
	if err != nil {
		return answer(c, "⚠ невалидный MAC: "+args[0])
	}

	ctx, cancel := context.WithTimeout(middleware.BaseContext(c), handlerTimeout)
	defer cancel()

	if err := m.exec(ctx, mac); err != nil {
		_ = answer(c, m.fail)
		return fmt.Errorf("/%s: %w", m.name, err)
	}
	return answer(c, m.done(mac), tele.ModeHTML)
}
