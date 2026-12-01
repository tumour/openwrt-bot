package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	tele "gopkg.in/telebot.v4"
)

// resilientPoller — long-poller с экспоненциальным backoff и state-transition
// логами. Замена tele.LongPoller, у которого два дефекта при недоступном
// Telegram (лежащий VPN-socks): мгновенный retry без паузы — busy-loop на CPU
// роутера при connection refused — и полная немота (ошибка логируется только
// при Verbose). Заодно чинит унаследованный дедлок: LongPoller шлёт в dest
// безусловно и может навсегда заблокировать Stop.
type resilientPoller struct {
	timeout time.Duration // server-side long-poll timeout для getUpdates
	// lastUpdateID и эпизоды offline/flooding читаются/пишутся только горутиной
	// Poll (как lastUpdateID у LongPoller) — мьютекс не нужен.
	lastUpdateID int
	// offline/flooding — открытые эпизоды для state-transition логов: Warn/Info
	// один раз на эпизод, повторы — Debug, иначе ночь без VPN или затяжной
	// шторм 429 вымывают 64КБ-кольцо logread.
	offline, flooding bool
	backoff           backoff // тесты инжектят малые значения
	// connected — состояние Telegram-канала, принадлежит telegram.Bot (его API
	// Connected); поллер лишь переключает его в state-transition точках.
	connected *atomic.Bool
	logger    *slog.Logger
}

const (
	// longPollTimeout — сколько Telegram держит getUpdates без апдейтов.
	longPollTimeout = 10 * time.Second
	// canceledRetryDelay — пауза после отмены Raw (см. retryDelay).
	canceledRetryDelay = time.Second
)

func newResilientPoller(logger *slog.Logger, connected *atomic.Bool) *resilientPoller {
	return &resilientPoller{
		timeout:   longPollTimeout,
		backoff:   newBackoff(),
		connected: connected,
		logger:    logger,
	}
}

// Poll реализует tele.Poller: крутит getUpdates до закрытия stop.
func (p *resilientPoller) Poll(b *tele.Bot, dest chan tele.Update, stop chan struct{}) {
	for {
		select {
		case <-stop:
			return
		default:
		}

		updates, err := p.getUpdates(b)
		if err != nil {
			if !sleep(stop, p.retryDelay(err)) {
				return
			}
			continue
		}

		p.markOnline()
		p.flooding = false
		for _, u := range updates {
			p.lastUpdateID = u.ID
			select {
			case dest <- u:
			case <-stop:
				// Недоставленный апдейт не потерян: offset подтверждается только
				// следующим getUpdates — после рестарта Telegram передоставит его.
				return
			}
		}
	}
}

// retryDelay разбирает ошибку getUpdates, ведёт state-transition логи и
// возвращает паузу до следующей попытки.
func (p *resilientPoller) retryDelay(err error) time.Duration {
	// Отмена Raw через stopClient = идёт Stop(): не логируем, ждём закрытия stop
	// (Start закроет его сразу после confirm). Пауза — страховка, чтобы
	// теоретическая отмена не из Stop не превратилась в busy-loop.
	if errors.Is(err, context.Canceled) {
		return canceledRetryDelay
	}

	// 429 — канал жив (сервер ответил), Telegram лишь просит паузу: это не
	// оффлайн, а если мы БЫЛИ в оффлайне — это восстановление, и сетевой backoff
	// больше неактуален (иначе эскалированные 60s пережили бы восстановление и
	// растянули следующий свежий обрыв).
	if flood, ok := errors.AsType[tele.FloodError](err); ok && flood.RetryAfter > 0 {
		p.markOnline()
		delay := time.Duration(flood.RetryAfter) * time.Second
		if !p.flooding {
			p.logger.Info("telegram rate limit, жду", "retry_after", delay)
			p.flooding = true
		} else {
			p.logger.Debug("telegram всё ещё rate limit", "retry_after", delay)
		}
		return delay
	}
	p.flooding = false

	delay := p.backoff.next()
	if !p.offline {
		p.connected.Store(false)
		p.logger.Warn("telegram недоступен, ухожу в retry", "err", err)
		p.offline = true
	} else {
		p.logger.Debug("telegram всё ещё недоступен", "err", err, "retry_in", delay)
	}
	return delay
}

// markOnline — сервер ответил: закрываем оффлайн-эпизод и сбрасываем сетевой
// backoff (следующий свежий обрыв начнёт с минимальной паузы).
func (p *resilientPoller) markOnline() {
	if p.offline {
		p.connected.Store(true)
		p.logger.Info("telegram снова доступен")
		p.offline = false
	}
	p.backoff.reset()
}

// sleep ждёт d или закрытия stop; false — stop закрыт, пора выходить.
func sleep(stop <-chan struct{}, d time.Duration) bool {
	select {
	case <-stop:
		return false
	case <-time.After(d):
		return true
	}
}

// getUpdates — паритет с telebot getUpdates (bot_raw.go): те же параметры и формат
// ответа. allowed_updates не передаём — эквивалент nil-слайса у LongPoller
// (Telegram использует дефолтный набор).
func (p *resilientPoller) getUpdates(b *tele.Bot) ([]tele.Update, error) {
	params := map[string]string{
		"offset":  strconv.Itoa(p.lastUpdateID + 1),
		"timeout": strconv.Itoa(int(p.timeout / time.Second)),
	}
	data, err := b.Raw("getUpdates", params)
	if err != nil {
		return nil, fmt.Errorf("getUpdates: %w", err)
	}
	var resp struct {
		Result []tele.Update `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("getUpdates: parse response: %w", err)
	}
	return resp.Result, nil
}
