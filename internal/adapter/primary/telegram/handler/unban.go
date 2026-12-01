package handler

import (
	"context"

	tele "gopkg.in/telebot.v3"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/presenter"
	"github.com/tumour/openwrt-bot/internal/app/device"
	"github.com/tumour/openwrt-bot/internal/domain"
)

// Unban — handler команды /unban <mac>. Симметричен Ban: тот же паттерн парсинга,
// валидации и вызова use case.
type Unban struct {
	uc *device.Unban
}

func NewUnban(uc *device.Unban) *Unban { return &Unban{uc: uc} }

func (h *Unban) Handle(c tele.Context) error {
	return macCommand{
		name: "unban",
		fail: "⚠ не удалось разбанить устройство",
		exec: func(ctx context.Context, mac domain.MAC) error {
			_, err := h.uc.Execute(ctx, device.UnbanInput{MAC: mac})
			return err
		},
		done: presenter.Unbanned,
	}.handle(c)
}
