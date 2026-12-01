package handler

import (
	"context"

	tele "gopkg.in/telebot.v4"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/presenter"
	"github.com/tumour/openwrt-bot/internal/app/device"
	"github.com/tumour/openwrt-bot/internal/domain"
)

// VPNOff — handler команды /vpnoff <mac>: пустить устройство мимо VPN.
// Тот же паттерн, что Ban: парсинг → value object → use case.
type VPNOff struct {
	uc *device.DisableVPN
}

func NewVPNOff(uc *device.DisableVPN) *VPNOff { return &VPNOff{uc: uc} }

func (h *VPNOff) Handle(c tele.Context) error {
	return macCommand{
		name: "vpnoff",
		fail: "⚠ не удалось вывести устройство из VPN",
		exec: func(ctx context.Context, mac domain.MAC) error {
			_, err := h.uc.Execute(ctx, device.DisableVPNInput{MAC: mac})
			return err
		},
		done: presenter.VPNOff,
	}.handle(c)
}
