package telegram

import (
	tele "gopkg.in/telebot.v3"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/handler"
)

// Handlers собирает все handlers, нужные боту. Передаются снаружи (composition
// root) — Bot их не создаёт сам. Группировка в struct даёт compile-time гарантию:
// добавил поле — забыл выставить = nil pointer dereference на старте, видно сразу.
type Handlers struct {
	Status    *handler.Status
	Ban       *handler.Ban
	Unban     *handler.Unban
	Devices   *handler.Devices // /list + callback-кнопки карточек
	SpeedTest *handler.SpeedTest
	VPNOff    *handler.VPNOff
	VPNOn     *handler.VPNOn
	Limit     *handler.Limit
	Unlimit   *handler.Unlimit
	Timers    *handler.Timers // /timers + флоу отложенных задач + /timer
}

// command — описание одной команды в ОДНОМ месте: и маршрут (handler), и пункт
// нативного меню Telegram. Единый источник, чтобы список не разъезжался между
// bot.Handle и SetCommands.
type command struct {
	name   string           // без ведущего "/" — формат Telegram BotCommand (lowercase)
	desc   string           // описание для меню (≡ / автодополнение по «/»), 3-256 симв.
	handle tele.HandlerFunc // что вызывать
	inMenu bool             // показывать в меню (алиасы вроде /start — false)
}

// commands — все команды бота. Порядок = порядок в меню Telegram.
// Единственное место, где меняем при добавлении команды: одна строка — и маршрут,
// и пункт меню подхватятся автоматически.
//
// MAC-команды (ban/unban/vpnoff/vpnon) из меню убраны (inMenu:false): тот же
// функционал доступен кнопками в карточках /list, а руками их набирают редко.
// Сами команды работают, если ввести текстом.
func commands(h Handlers) []command {
	return []command{
		{"list", "Устройства в сети: бан и VPN по кнопкам", h.Devices.HandleList, true},
		{"status", "Статус роутера: uptime, нагрузка, память, температура", h.Status.Handle, true},
		{"speedtest", "Замер скорости интернет-канала", h.SpeedTest.Handle, true},
		{"timers", "Отложенные таймеры: бан/VPN по расписанию", h.Timers.HandleRoot, true},
		{"ban", "Забанить устройство: /ban AA:BB:CC:DD:EE:FF", h.Ban.Handle, false},
		{"unban", "Разбанить устройство: /unban AA:BB:CC:DD:EE:FF", h.Unban.Handle, false},
		{"vpnoff", "Пустить устройство мимо VPN: /vpnoff AA:BB:CC:DD:EE:FF", h.VPNOff.Handle, false},
		{"vpnon", "Вернуть устройство в VPN: /vpnon AA:BB:CC:DD:EE:FF", h.VPNOn.Handle, false},
		{"limit", "Ограничить скорость: /limit AA:BB:CC:DD:EE:FF 512 (КБ/с)", h.Limit.Handle, false},
		{"unlimit", "Снять лимит скорости: /unlimit AA:BB:CC:DD:EE:FF", h.Unlimit.Handle, false},
		{
			"timer", "Таймер вручную: /timer AA:BB:CC:DD:EE:FF ban 45 (ban|unban|vpnoff|vpnon, минуты)",
			h.Timers.HandleSchedule, false,
		},
		{"start", "Привет + клавиатура управления", startHandler(), false},
	}
}

// Постоянная reply-клавиатура (живёт под полем ввода, видна всегда — в отличие
// от нативного меню, зарытого в «≡») определена в handler (keyboard.go):
// хендлеры прикрепляют её к текстовым ответам, router только вешает маршруты.

// greeting — приветствие с ориентировкой по кнопкам. Единый текст для /start
// и анонса после рестарта (bot.announceKeyboard): юзер видит одно и то же
// сообщение в обоих случаях, тексты не разъезжаются.
const greeting = "Роутер на связи 🛜\n\n" +
	"Управление — кнопками внизу. Бан и VPN per-device — в карточках устройств (📱 Устройства), " +
	"отложенные по времени — в ⏰ Таймеры."

// startHandler — /start: приветствие + установка постоянной клавиатуры.
func startHandler() tele.HandlerFunc {
	return func(c tele.Context) error {
		return c.Send(greeting, handler.MainKeyboard())
	}
}

// registerRoutes маппит команды Telegram на handler'ы, вешает кнопки
// постоянной клавиатуры и callback'и inline-кнопок (карточки устройств).
func registerRoutes(bot *tele.Bot, h Handlers) {
	for _, c := range commands(h) {
		bot.Handle("/"+c.name, c.handle)
	}
	bot.Handle(&handler.BtnDevices, h.Devices.HandleList)
	bot.Handle(&handler.BtnStatus, h.Status.Handle)
	bot.Handle(&handler.BtnSpeedTest, h.SpeedTest.Handle)
	bot.Handle(&handler.BtnTimers, h.Timers.HandleRoot)
	h.Devices.RegisterCallbacks(bot)
	h.Timers.RegisterCallbacks(bot)
}

// menuCommands — пункты для нативного меню Telegram (кнопка ≡ + автодополнение).
// Отбирает из commands только помеченные inMenu (без алиасов).
func menuCommands(h Handlers) []tele.Command {
	cmds := commands(h)
	menu := make([]tele.Command, 0, len(cmds))
	for _, c := range cmds {
		if c.inMenu {
			menu = append(menu, tele.Command{Text: c.name, Description: c.desc})
		}
	}
	return menu
}
