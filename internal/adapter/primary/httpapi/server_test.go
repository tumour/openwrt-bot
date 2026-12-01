package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// testLogger — slog в никуда: тестам важен поток управления, не вывод.
func testLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// listenLoopback занимает свободный порт на 127.0.0.1; закрытие — в t.Cleanup
// (повторный Close после serve безвреден, ошибку не проверяем намеренно).
func listenLoopback(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func testDeps() Deps {
	return Deps{TelegramUp: func() bool { return true }}
}

// do прогоняет запрос через полный Handler сервера (роуты + access-лог).
func do(s *Server, method, target string, body io.Reader) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, body))
	return rec
}

func TestServe_ServesAndShutsDownGracefully(t *testing.T) {
	ln := listenLoopback(t)
	s := NewServer(ln.Addr().String(), testLogger(), testDeps())

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.serve(ctx, ln) }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ln.Addr().String()+healthPath, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	var health healthResponse
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Errorf("тело /health не декодируется: %v", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve() = %v, want nil (штатная отмена)", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve не завершился после отмены ctx")
	}
}

// Занятый порт — класс config-ошибок: Run обязан вернуть ошибку сразу.
func TestRun_ListenError(t *testing.T) {
	ln := listenLoopback(t)
	s := NewServer(ln.Addr().String(), testLogger(), testDeps())
	if err := s.Run(t.Context()); err == nil {
		t.Fatal("Run() = nil на занятом порту, want error")
	}
}

func TestHealth_TelegramState(t *testing.T) {
	for _, tc := range []struct {
		name string
		up   bool
		want string
	}{
		{"connected", true, "connected"},
		{"connecting", false, "connecting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := testDeps()
			deps.TelegramUp = func() bool { return tc.up }
			rec := do(NewServer("127.0.0.1:0", testLogger(), deps), http.MethodGet, healthPath, nil)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			var health healthResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
				t.Fatalf("тело не декодируется: %v", err)
			}
			if health.Status != "ok" || health.Telegram != tc.want {
				t.Errorf("health = %+v, want status=ok telegram=%s", health, tc.want)
			}
		})
	}
}
