package handler

import (
	"context"

	tele "gopkg.in/telebot.v4"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/presenter"
	"github.com/tumour/openwrt-bot/internal/app/device"
	"github.com/tumour/openwrt-bot/internal/domain"
)

// Ban — handler команды /ban <mac>. Парсит аргумент, валидирует через value object,
// вызывает use case. Сам не знает ни о nftables, ни о форме ответа Telegram.
type Ban struct {
	uc *device.Ban
}

func NewBan(uc *device.Ban) *Ban { return &Ban{uc: uc} }

func (h *Ban) Handle(c tele.Context) error {
	return macCommand{
		name: "ban",
		fail: "⚠ не удалось забанить устройство",
		exec: func(ctx context.Context, mac domain.MAC) error {
			_, err := h.uc.Execute(ctx, device.BanInput{MAC: mac})
			return err
		},
		done: presenter.Banned,
	}.handle(c)
}
