// Package yandexmirror — реализация network.SpeedTestPort поверх зеркала
// Яндекса: замер скачиванием начала свежего ISO Ubuntu, который
// mirror.yandex.ru отдаёт через свой CDN. Внешних утилит на роутере не нужно.
//
// Почему ISO, а не любой файл зеркала: сам mirror.yandex.ru режет скорость
// ~12 Мбит/с на соединение, а ISO редиректит на CDN — там канал упирается
// уже в провайдера (замер 2026-12: зеркало 16–21, CDN ~100 Мбит/с в поток).
// Имя ISO меняется с каждым точечным релизом, поэтому берём его из SHA256SUMS
// релиза — простой текст стабильного формата, а не HTML-листинг.
package yandexmirror

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tumour/openwrt-bot/internal/app/network"
)

// ListURL — SHA256SUMS релиза Ubuntu 24.04 LTS (noble). Каталог живёт на
// зеркале до конца поддержки noble (2029) — тогда сменить на следующий LTS.
const ListURL = "https://mirror.yandex.ru/ubuntu-releases/noble/SHA256SUMS"

const (
	// sampleBytes — объём выборки: на 100 Мбит/с это ~4 с.
	sampleBytes = 50 << 20
	// sampleTime — потолок на скачивание выборки: медленный канал не ждём до
	// конца, скорость считается по тому, что успело прийти.
	sampleTime = 10 * time.Second
	// maxListBytes — потолок на SHA256SUMS (реальный — меньше килобайта).
	maxListBytes = 64 << 10
	// tlsHandshakeTimeout — рукопожатие не должно съесть весь бюджет замера.
	tlsHandshakeTimeout = 10 * time.Second
)

var (
	errNoISO            = errors.New("в SHA256SUMS нет live-server ISO")
	errUnexpectedStatus = errors.New("неожиданный HTTP-статус")
	// errShortSample — тело кончилось раньше выборки: вместо ISO пришло что-то
	// короткое (заглушка, капча CDN). Скорость по нему — мусор, не результат.
	errShortSample = errors.New("сервер отдал меньше выборки")
	// errSampleDone — причина отмены запроса по истечении sampleTime: штатный
	// конец выборки, отличимый от отмены извне.
	errSampleDone = errors.New("время выборки истекло")
)

// Client — замер скорости по зеркалу Яндекса. Поля sample* — константы кода,
// не конфиг; тесты подставляют малые значения.
type Client struct {
	http        *http.Client
	listURL     string
	sampleBytes int64
	sampleTime  time.Duration
}

func NewClient(listURL string) *Client {
	return &Client{
		listURL:     listURL,
		sampleBytes: sampleBytes,
		sampleTime:  sampleTime,
		http: &http.Client{Transport: &http.Transport{
			// Напрямую через провайдера: HTTPS_PROXY в env бота — VPN-socks для
			// Telegram, а меряем канал роутера.
			Proxy: nil,
			// Новое соединение на каждый запрос — время TCP-соединения с CDN
			// (задержка) есть в каждом замере.
			DisableKeepAlives: true,
			// Считаем байты как они пришли по сети, без прозрачной распаковки.
			DisableCompression:  true,
			TLSHandshakeTimeout: tlsHandshakeTimeout,
		}},
	}
}

// Measure реализует network.SpeedTestPort.
func (c *Client) Measure(ctx context.Context) (network.SpeedResult, error) {
	list, err := url.Parse(c.listURL)
	if err != nil {
		return network.SpeedResult{}, fmt.Errorf("адрес списка %q: %w", c.listURL, err)
	}
	isoURL, err := c.isoURL(ctx, list)
	if err != nil {
		return network.SpeedResult{}, err
	}
	mbps, latency, err := c.download(ctx, isoURL)
	if err != nil {
		return network.SpeedResult{}, err
	}
	return network.SpeedResult{
		DownloadMbps: mbps,
		LatencyMs:    float64(latency) / float64(time.Millisecond),
		Server:       list.Host,
	}, nil
}

// isoURL читает SHA256SUMS и строит адрес свежего live-server ISO рядом с ним.
func (c *Client) isoURL(ctx context.Context, list *url.URL) (string, error) {
	resp, err := c.get(ctx, c.listURL, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	sums, err := io.ReadAll(io.LimitReader(resp.Body, maxListBytes))
	if err != nil {
		return "", fmt.Errorf("чтение %s: %w", c.listURL, err)
	}
	name := latestISO(string(sums))
	if name == "" {
		return "", fmt.Errorf("%s: %w", c.listURL, errNoISO)
	}
	return list.JoinPath("..", name).String(), nil
}

// isoLineRe — строка SHA256SUMS с live-server ISO: «<hash> *<имя>» (бинарный
// режим sha256sum) или «<hash>  <имя>» (текстовый).
var isoLineRe = regexp.MustCompile(`(?m)^[0-9a-f]+ [ *](ubuntu-[0-9.]+-live-server-amd64\.iso)$`)

// latestISO — последний live-server ISO из списка: зеркало перечисляет
// точечные релизы по возрастанию, свежий — последний.
func latestISO(sums string) string {
	m := isoLineRe.FindAllStringSubmatch(sums, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1][1]
}

// download качает выборку и возвращает скорость (Мбит/с) и время TCP-соединения
// с сервером, отдавшим тело (CDN после редиректа). Скорость — по телу: от
// первого байта ответа до конца выборки, без рукопожатий и редиректа.
func (c *Client) download(ctx context.Context, isoURL string) (float64, time.Duration, error) {
	var connect connectTimer
	trace := &httptrace.ClientTrace{ConnectStart: connect.start, ConnectDone: connect.done}
	// Своя отмена для выборки: истечение sampleTime — штатный конец замера
	// (причина errSampleDone), а отмена родительского ctx (shutdown) — ошибка.
	reqCtx, cancel := context.WithCancelCause(httptrace.WithClientTrace(ctx, trace))
	defer cancel(nil)

	header := http.Header{"Range": {"bytes=0-" + strconv.FormatInt(c.sampleBytes-1, 10)}}
	resp, err := c.get(reqCtx, isoURL, header)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	// Таймер — от первого байта: редирект и рукопожатия бюджет выборки не едят
	// (их ограничивает ctx хендлера).
	start := time.Now()
	stop := time.AfterFunc(c.sampleTime, func() { cancel(errSampleDone) })
	defer stop.Stop()
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, c.sampleBytes))
	elapsed := time.Since(start)

	if ctx.Err() != nil {
		return 0, 0, fmt.Errorf("замер прерван: %w", ctx.Err())
	}
	sampleDone := errors.Is(context.Cause(reqCtx), errSampleDone)
	switch {
	case err != nil && !sampleDone:
		return 0, 0, fmt.Errorf("чтение %s: %w", isoURL, err)
	case n == 0 || (!sampleDone && n < c.sampleBytes):
		return 0, 0, fmt.Errorf("%s: %w (%d байт)", isoURL, errShortSample, n)
	}
	const bitsPerByte, bitsPerMbit = 8, 1e6
	return float64(n) * bitsPerByte / elapsed.Seconds() / bitsPerMbit, connect.last(), nil
}

// connectTimer — время TCP-соединения для httptrace. Попытки к разным адресам
// идут параллельно (happy eyeballs: v6 и v4, несколько A-записей), поэтому
// старт хранится по адресу — иначе поздний старт второй попытки исказил бы
// длительность первой.
type connectTimer struct {
	starts sync.Map     // addr → time.Time
	lastNs atomic.Int64 // длительность последнего успешного соединения
}

func (t *connectTimer) start(_, addr string) { t.starts.Store(addr, time.Now()) }

func (t *connectTimer) done(_, addr string, err error) {
	if v, ok := t.starts.Load(addr); ok && err == nil {
		if started, ok := v.(time.Time); ok {
			t.lastNs.Store(int64(time.Since(started)))
		}
	}
}

func (t *connectTimer) last() time.Duration { return time.Duration(t.lastNs.Load()) }

// get выполняет GET и проверяет статус (200 или 206 — ответ на Range).
func (c *Client) get(ctx context.Context, rawURL string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("запрос %s: %w", rawURL, err)
	}
	maps.Copy(req.Header, header)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("замер прерван: %w", ctx.Err())
		}
		return nil, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %w %d", rawURL, errUnexpectedStatus, resp.StatusCode)
	}
	return resp, nil
}
