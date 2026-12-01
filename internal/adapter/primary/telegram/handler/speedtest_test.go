package handler

import (
	"context"
	"errors"
	"strings"
	"testing"

	tele "gopkg.in/telebot.v4"

	"github.com/tumour/openwrt-bot/internal/app/network"
)

// fakeBot — мок tele.API (embed нилового интерфейса): только Send и Delete,
// которые трогает SpeedTest; любой другой вызов уронит тест паникой.
type fakeBot struct {
	tele.API

	sentOpts [][]any         // опции каждого Send — для проверки «⏳ без клавиатуры»
	deleted  []tele.Editable // что удалили
}

func (b *fakeBot) Send(_ tele.Recipient, _ any, opts ...any) (*tele.Message, error) {
	b.sentOpts = append(b.sentOpts, opts)
	return &tele.Message{ID: 7, Chat: &tele.Chat{ID: 1}}, nil
}

func (b *fakeBot) Delete(msg tele.Editable) error {
	b.deleted = append(b.deleted, msg)
	return nil
}

// speedCtx — fakeCtx с ботом и получателем: SpeedTest шлёт «⏳» через Bot().
type speedCtx struct {
	fakeCtx

	bot *fakeBot
}

func (c *speedCtx) Bot() tele.API             { return c.bot }
func (c *speedCtx) Recipient() tele.Recipient { return &tele.User{ID: 1} }

type stubSpeed struct {
	res network.SpeedResult
	err error
}

func (s stubSpeed) Measure(context.Context) (network.SpeedResult, error) { return s.res, s.err }

// Регресс итерации 15: «⏳» с reply-клавиатурой Telegram не даёт
// редактировать — результат молча терялся. Теперь «⏳» без клавиатуры,
// итог — новым сообщением, «⏳» удаляется.
func TestSpeedTest_ResultReplacesInterim(t *testing.T) {
	cases := []struct {
		name    string
		port    stubSpeed
		wantErr error
		want    string // подстрока итогового сообщения
	}{
		{"tool missing", stubSpeed{err: network.ErrToolMissing}, network.ErrToolMissing, "librespeed-cli не установлен"},
		{"ok", stubSpeed{res: network.SpeedResult{DownloadMbps: 93.4, UploadMbps: 41.2}}, nil, "93"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &speedCtx{bot: &fakeBot{}}
			err := NewSpeedTest(network.NewRunSpeedTest(tc.port)).Handle(c)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if len(c.bot.sentOpts) != 1 {
				t.Fatalf("«⏳» отправлен %d раз, want 1", len(c.bot.sentOpts))
			}
			for _, o := range c.bot.sentOpts[0] {
				if _, ok := o.(*tele.ReplyMarkup); ok {
					t.Error("«⏳» с клавиатурой — Telegram не даст его удалить/править как итог")
				}
			}
			if len(c.sent) != 1 || !strings.Contains(c.sent[0], tc.want) {
				t.Errorf("итог = %q, want одно сообщение с %q", c.sent, tc.want)
			}
			if len(c.bot.deleted) != 1 {
				t.Errorf("«⏳» удалён %d раз, want 1", len(c.bot.deleted))
			}
		})
	}
}
