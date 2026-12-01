package presenter

import (
	"fmt"
	"html"
	"strings"

	"github.com/tumour/openwrt-bot/internal/app/network"
)

// SpeedTest форматирует результат замера (HTML). Имя сервера — внешние данные
// адаптера и экранируется обязательно: раньше «_» или «*» в имени ломали
// Markdown-разметку, Telegram отвечал 400 «can't parse entities», Edit падал —
// и юзер навсегда оставался с «⏳ замеряю…».
func SpeedTest(r network.SpeedResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "⬇ <b>Download:</b> %.1f Mbps\n", r.DownloadMbps)
	fmt.Fprintf(&b, "📶 <b>Ping:</b> %.0f ms\n", r.LatencyMs)
	if r.Server != "" {
		fmt.Fprintf(&b, "<i>сервер: %s</i>", html.EscapeString(r.Server))
	}
	return b.String()
}
