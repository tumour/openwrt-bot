package network

import "context"

// SpeedTestPort замеряет скорость интернет-канала роутера (реализация —
// adapter/secondary/yandexmirror). Замер локальный для роутера — трафик идёт
// напрямую через ISP, не через VPN: TPROXY ловит только форвард LAN, не output
// самого роутера, а прокси из env бота (он для Telegram) адаптер обязан обходить.
type SpeedTestPort interface {
	Measure(ctx context.Context) (SpeedResult, error)
}

// SpeedResult — итог замера. Живёт здесь, а не в domain/, потому что это
// техническая метрика канала, а не часть доменной модели "устройство в сети".
type SpeedResult struct {
	DownloadMbps float64
	LatencyMs    float64 // время установки TCP-соединения с сервером ≈ RTT
	Server       string  // кто отдавал данные, "" если неизвестно
}
