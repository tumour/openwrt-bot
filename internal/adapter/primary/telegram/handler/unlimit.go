package handler

import (
	"context"

	tele "gopkg.in/telebot.v4"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/presenter"
	"github.com/tumour/openwrt-bot/internal/app/device"
	"github.com/tumour/openwrt-bot/internal/domain"
)

// Unlimit — handler команды /unlimit <mac>. Симметричен Unban; снятие
// отсутствующего лимита — такой же молчаливый успех (идемпотентный порт).
type Unlimit struct {
	uc *device.RemoveLimit
}

func NewUnlimit(uc *device.RemoveLimit) *Unlimit { return &Unlimit{uc: uc} }

func (h *Unlimit) Handle(c tele.Context) error {
	return macCommand{
		name: "unlimit",
		fail: "⚠ не удалось снять лимит скорости",
		exec: func(ctx context.Context, mac domain.MAC) error {
			_, err := h.uc.Execute(ctx, device.RemoveLimitInput{MAC: mac})
			return err
		},
		done: presenter.Unlimited,
	}.handle(c)
}
