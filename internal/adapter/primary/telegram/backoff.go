package telegram

import "time"

// backoff — экспоненциальная задержка между повторами: minDelay, ×2, … до maxDelay.
// Используется connect-фазой Run и поллером — обоим нужен один и тот же ритм
// «не долбить лежащий socks, но быстро вернуться, когда сеть оживёт».
// НЕ потокобезопасен: каждый потребитель держит свой экземпляр в одной горутине.
type backoff struct {
	minDelay, maxDelay time.Duration
	cur                time.Duration // 0 = следующий next() вернёт minDelay
}

// Параметры подключения к Telegram: 5s→10→20→40→60, дальше по 60. Константы
// кода, не конфиг: тюнить их по месту незачем, а тесты инжектят малые значения
// прямо в поля структуры.
const (
	backoffInitial = 5 * time.Second
	backoffCap     = time.Minute
)

func newBackoff() backoff {
	return backoff{minDelay: backoffInitial, maxDelay: backoffCap}
}

// next возвращает следующую задержку и удваивает текущую вплоть до maxDelay.
func (b *backoff) next() time.Duration {
	if b.cur == 0 {
		b.cur = b.minDelay
	} else {
		b.cur = min(b.cur*2, b.maxDelay)
	}
	return b.cur
}

// reset возвращает backoff в исходное состояние — зовётся после успешного вызова.
func (b *backoff) reset() { b.cur = 0 }
