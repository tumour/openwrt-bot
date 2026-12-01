package handler

import (
	"context"
	"errors"
	"fmt"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/middleware"
	"github.com/tumour/openwrt-bot/internal/adapter/primary/telegram/presenter"
	"github.com/tumour/openwrt-bot/internal/app/network"
)

// SpeedTest — handler для /speedtest. Отличается от остальных двумя вещами:
//  1. Замер длится секунды-десятки секунд → свой таймаут больше общего handlerTimeout.
//  2. Сразу шлём «⏳ замеряю…» — пользователь видит, что бот не завис; итог
//     приходит новым сообщением, а «⏳» удаляется (почему не Edit — см. Handle).
type SpeedTest struct {
	uc *network.RunSpeedTest
}

func NewSpeedTest(uc *network.RunSpeedTest) *SpeedTest {
	return &SpeedTest{uc: uc}
}

// speedtestTimeout — потолок на весь замер: список файлов + выборка (сама
// выборка ограничена адаптером ~10 с) + рукопожатия, с запасом.
const speedtestTimeout = 30 * time.Second

func (h *SpeedTest) Handle(c tele.Context) error {
	// Не Edit «⏳» результатом: Telegram отказывает в правке сообщения с
	// reply-клавиатурой («message can't be edited»), а клавиатура обязана ехать
	// с каждым текстовым ответом (см. answer). Поэтому «⏳» — без клавиатуры,
	// итог — новым сообщением через answer, «⏳» затем удаляем.
	interim, err := c.Bot().Send(c.Recipient(), "⏳ Замеряю скорость канала, ~10 с…")
	if err != nil {
		return fmt.Errorf("/speedtest: send: %w", err)
	}

	ctx, cancel := context.WithTimeout(middleware.BaseContext(c), speedtestTimeout)
	defer cancel()

	out, err := h.uc.Execute(ctx, network.RunSpeedTestInput{})
	if err != nil {
		return errors.Join(fmt.Errorf("/speedtest: %w", err), replaceInterim(c, interim, "⚠ не удалось замерить скорость"))
	}
	return replaceInterim(c, interim, presenter.SpeedTest(out.Result), tele.ModeHTML)
}

// replaceInterim показывает итог замера новым сообщением и убирает «⏳».
// Итог — первым: если удаление не удастся, юзер всё равно увидит результат.
func replaceInterim(c tele.Context, interim *tele.Message, text string, opts ...any) error {
	if err := answer(c, text, opts...); err != nil {
		return fmt.Errorf("/speedtest: answer: %w", err)
	}
	if err := c.Bot().Delete(interim); err != nil {
		return fmt.Errorf("/speedtest: delete interim: %w", err)
	}
	return nil
}
