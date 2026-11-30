package telegram

import (
	"math"
	"testing"
)

func TestFormatInt(t *testing.T) {
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{7, "7"},
		{999, "999"},
		{1000, "1" + nbsp + "000"},
		{2138.4, "2" + nbsp + "138"},
		{2138.5, "2" + nbsp + "139"},
		{1234567, "1" + nbsp + "234" + nbsp + "567"},
		{-1234, minus + "1" + nbsp + "234"},
		{math.NaN(), dash},
		{math.Inf(1), dash},
	}
	for _, tt := range tests {
		if got := formatInt(tt.in); got != tt.want {
			t.Errorf("formatInt(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFormatTenge(t *testing.T) {
	if got, want := formatTenge(7999), "7"+nbsp+"999"+nbsp+"₸"; got != want {
		t.Errorf("formatTenge = %q, want %q", got, want)
	}
}

func TestFormatDecimal(t *testing.T) {
	tests := []struct {
		in       float64
		decimals int
		want     string
	}{
		{68.85, 2, "68,85"},
		{458.13, 2, "458,13"},
		{1234.5, 2, "1" + nbsp + "234,50"},
		{0.5, -1, "0,5"},
		{12.5, -1, "12,5"},
		{10, -1, "10"},
		{300, -1, "300"},
		{1000000, -1, "1" + nbsp + "000" + nbsp + "000"},
		{-1.5, -1, minus + "1,5"},
	}
	for _, tt := range tests {
		if got := formatDecimal(tt.in, tt.decimals); got != tt.want {
			t.Errorf("formatDecimal(%v, %d) = %q, want %q", tt.in, tt.decimals, got, tt.want)
		}
	}
}

func TestFormatPercents(t *testing.T) {
	signed := []struct {
		in   float64
		want string
	}{
		{306.4, "+306%"},
		{306.5, "+307%"},
		{0.4, "0%"},
		{-0.4, "0%"},
		{0, "0%"},
		{-11.6, minus + "12%"},
		{1234, "+1" + nbsp + "234%"},
		{math.NaN(), dash},
	}
	for _, tt := range signed {
		if got := formatSignedPct(tt.in); got != tt.want {
			t.Errorf("formatSignedPct(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
	plain := map[float64]string{10: "10%", 12.5: "12,5%", 0.5: "0,5%"}
	for in, want := range plain {
		if got := formatPlainPct(in); got != want {
			t.Errorf("formatPlainPct(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"  много   пробелов \n тут ", 40, "много пробелов тут"},
		{"абвгдеёжзи", 5, "абвг…"},
		{"金属网格文件架 桌面 A4 文件收纳架", 8, "金属网格文件架…"},
		{"abc", 3, "abc"},
	}
	for _, tt := range tests {
		if got := truncateRunes(tt.in, tt.n); got != tt.want {
			t.Errorf("truncateRunes(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
		}
	}
}

func TestThumbnailURL(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{
			"https://img.alicdn.com/img/ibank/O1CN01_!!1-0-cib.jpg",
			"https://img.alicdn.com/img/ibank/O1CN01_!!1-0-cib.jpg_220x220.jpg",
		},
		{ // already resized
			"https://img.alicdn.com/img/ibank/O1CN01_!!1-0-cib.jpg_400x400.jpg",
			"https://img.alicdn.com/img/ibank/O1CN01_!!1-0-cib.jpg_400x400.jpg",
		},
		{ // other host: untouched
			"https://resources.cdn-kaspi.kz/img/m/p/medium.jpg",
			"https://resources.cdn-kaspi.kz/img/m/p/medium.jpg",
		},
		{ // query string: untouched
			"https://img.alicdn.com/a.jpg?x=1",
			"https://img.alicdn.com/a.jpg?x=1",
		},
	}
	for _, tt := range tests {
		if got := thumbnailURL(tt.in); got != tt.want {
			t.Errorf("thumbnailURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
