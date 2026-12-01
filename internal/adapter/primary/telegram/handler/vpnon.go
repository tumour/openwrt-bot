package handler

import (
	"context"

	tele "gopkg.in/telebot.v3"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/presenter"
	"github.com/tumour/openwrt-bot/internal/app/device"
	"github.com/tumour/openwrt-bot/internal/domain"
)

// VPNOn — handler команды /vpnon <mac>: вернуть устройство в VPN
// (убрать из сета обхода). Симметричен VPNOff.
type VPNOn struct {
	uc *device.EnableVPN
}

func NewVPNOn(uc *device.EnableVPN) *VPNOn { return &VPNOn{uc: uc} }

func (h *VPNOn) Handle(c tele.Context) error {
	return macCommand{
		name: "vpnon",
		fail: "⚠ не удалось вернуть устройство в VPN",
		exec: func(ctx context.Context, mac domain.MAC) error {
			_, err := h.uc.Execute(ctx, device.EnableVPNInput{MAC: mac})
			return err
		},
		done: presenter.VPNOn,
	}.handle(c)
}
