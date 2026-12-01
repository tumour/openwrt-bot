package presenter

import (
	"testing"
	"time"
)

func TestUptime(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "00h 00m"},
		{59 * time.Second, "00h 00m"},
		{90 * time.Minute, "01h 30m"},
		{23*time.Hour + 59*time.Minute + 59*time.Second, "23h 59m"},
		{24 * time.Hour, "1d 00h 00m"},
		{3*24*time.Hour + 4*time.Hour + 5*time.Minute, "3d 04h 05m"},
	}
	for _, c := range cases {
		if got := uptime(c.d); got != c.want {
			t.Errorf("uptime(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestKB(t *testing.T) {
	cases := []struct {
		v    uint64
		want string
	}{
		{0, "0 KB"},
		{1023, "1023 KB"},
		{1024, "1.0 MB"},
		{1536, "1.5 MB"},
		{1024*1024 - 52, "1023.9 MB"}, // последнее значение в МБ
		{1024*1024 - 51, "1.00 GB"},   // дальше %.1f дал бы «1024.0 MB»
		{1024*1024 - 1, "1.00 GB"},
		{1024 * 1024, "1.00 GB"},
		{3 * 1024 * 1024 / 2, "1.50 GB"},
	}
	for _, c := range cases {
		if got := kb(c.v); got != c.want {
			t.Errorf("kb(%d) = %q, want %q", c.v, got, c.want)
		}
	}
}
