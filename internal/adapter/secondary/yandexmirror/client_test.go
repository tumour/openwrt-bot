package yandexmirror

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Реальный фрагмент ubuntu-releases/noble/SHA256SUMS с зеркала (2026-12):
// несколько точечных релизов вперемешку с desktop/wsl.
const realSums = `faab *ubuntu-24.04.3-desktop-amd64.iso
c351 *ubuntu-24.04.3-live-server-amd64.iso
e907 *ubuntu-24.04.4-live-server-amd64.iso
97f3 *ubuntu-24.04.5-live-server-amd64.iso
bb41 *ubuntu-24.04.5-wsl-amd64.wsl
4da4 *ubuntu-24.04.5.1-desktop-amd64.iso
`

func TestLatestISO(t *testing.T) {
	cases := []struct {
		name, sums, want string
	}{
		{"берём последний live-server", realSums, "ubuntu-24.04.5-live-server-amd64.iso"},
		{"без звёздочки (текстовый режим sha256sum)", "aa  ubuntu-24.04.6-live-server-amd64.iso\n", "ubuntu-24.04.6-live-server-amd64.iso"},
		{"нет live-server", "aa *ubuntu-24.04.5-desktop-amd64.iso\n", ""},
		{"пусто", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := latestISO(tc.sums); got != tc.want {
				t.Errorf("latestISO() = %q, want %q", got, tc.want)
			}
		})
	}
}

// mirror — фейковое зеркало: SHA256SUMS + ISO-путь, который (как настоящее
// зеркало) редиректит на отдельный «CDN»-сервер с телом.
type mirror struct {
	list, cdn *httptest.Server
	gotRange  atomic.Value // string: Range, дошедший до CDN после редиректа (пишет горутина сервера)
}

func newMirror(t *testing.T, sums string, body func(w http.ResponseWriter)) *mirror {
	t.Helper()
	m := &mirror{}
	m.cdn = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.gotRange.Store(r.Header.Get("Range"))
		body(w)
	}))
	m.list = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS"):
			_, _ = w.Write([]byte(sums))
		case strings.HasSuffix(r.URL.Path, ".iso"):
			http.Redirect(w, r, m.cdn.URL+"/cdn.iso", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.cdn.Close)
	t.Cleanup(m.list.Close)
	return m
}

func (m *mirror) client() *Client { return NewClient(m.list.URL + "/ubuntu-releases/noble/SHA256SUMS") }

func TestMeasure_FollowsRedirectAndCapsSample(t *testing.T) {
	m := newMirror(t, realSums, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(make([]byte, 4096)) // больше выборки: читать обязаны ровно sampleBytes
	})
	c := m.client()
	c.sampleBytes = 1000

	res, err := c.Measure(t.Context())
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if got, _ := m.gotRange.Load().(string); got != "bytes=0-999" {
		t.Errorf("Range на CDN = %q, want bytes=0-999 (заголовок должен пережить редирект)", got)
	}
	if res.DownloadMbps <= 0 {
		t.Errorf("DownloadMbps = %v, want > 0", res.DownloadMbps)
	}
	if res.LatencyMs <= 0 {
		t.Errorf("LatencyMs = %v, want > 0 (время TCP-соединения с CDN)", res.LatencyMs)
	}
	if want := strings.TrimPrefix(m.list.URL, "http://"); res.Server != want {
		t.Errorf("Server = %q, want %q", res.Server, want)
	}
}

// Медленный канал: выборку не ждём до конца — по истечении sampleTime
// считаем скорость по тому, что успело прийти.
func TestMeasure_SlowLinkStopsAtSampleTime(t *testing.T) {
	m := newMirror(t, realSums, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusOK)
		for range 50 {
			if _, err := w.Write(make([]byte, 100)); err != nil {
				return
			}
			_ = http.NewResponseController(w).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	})
	c := m.client()
	c.sampleTime = 150 * time.Millisecond

	start := time.Now()
	res, err := c.Measure(t.Context())
	if err != nil {
		t.Fatalf("Measure: %v (истечение sampleTime — штатный конец выборки, не ошибка)", err)
	}
	if res.DownloadMbps <= 0 {
		t.Errorf("DownloadMbps = %v, want > 0", res.DownloadMbps)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("замер длился %v — sampleTime не соблюдён", took)
	}
}

// Отмена извне (shutdown) — ошибка, а не «успешный» замер по обрывку, и
// возврат сразу, а не по истечении выборки.
func TestMeasure_ParentCancelIsError(t *testing.T) {
	release := make(chan struct{})
	m := newMirror(t, realSums, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("x"))
		_ = http.NewResponseController(w).Flush()
		<-release // держим тело открытым, пока тест не закончит
	})
	t.Cleanup(func() { close(release) }) // до Close серверов (Cleanup — LIFO)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := m.client().Measure(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("Measure вернулся через %v — отмена не прервала чтение", took)
	}
}

func TestMeasure_Errors(t *testing.T) {
	cases := []struct {
		name string
		sums string
		body func(w http.ResponseWriter)
		want error
	}{
		{"в списке нет ISO", "aa *ubuntu-24.04.5-desktop-amd64.iso\n", nil, errNoISO},
		{"CDN не отдал файл", realSums, func(w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) }, errUnexpectedStatus},
		{"пустое тело", realSums, func(w http.ResponseWriter) { w.WriteHeader(http.StatusOK) }, errShortSample},
		// Капча/заглушка CDN со статусом 200: короткое тело кончилось до выборки
		// и до sampleTime — иначе «скорость» вышла бы в тысячи Мбит/с.
		{"короткая заглушка 200", realSums, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>captcha</html>"))
		}, errShortSample},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMirror(t, tc.sums, tc.body)
			if _, err := m.client().Measure(t.Context()); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// Замер — канала роутера: у бота в env HTTPS_PROXY (VPN-socks для Telegram),
// и транспорт по умолчанию увёл бы замер в VPN.
func TestNewClient_BypassesProxy(t *testing.T) {
	tr, ok := NewClient(ListURL).http.Transport.(*http.Transport)
	if !ok {
		t.Fatal("транспорт — не *http.Transport")
	}
	if tr.Proxy != nil {
		t.Error("Proxy задан — замер пойдёт через HTTPS_PROXY, а не напрямую")
	}
}
