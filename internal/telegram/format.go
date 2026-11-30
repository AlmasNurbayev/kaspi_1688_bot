package telegram

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// nbsp is the thousands separator and the gap before the tenge sign.
	// A no-break space keeps "2 138" in one piece inside a narrow table cell,
	// and unlike U+202F it is present in every Telegram client font.
	nbsp = " "
	// minus is the typographic minus sign used for negative percentages.
	minus = "−"
	// dash marks an empty table cell.
	dash = "—"
	// tenge is the currency sign.
	tenge = "₸"
)

// formatInt rounds v to an integer and groups the digits by three:
// 2138.4 -> "2 138" (no-break space), -1234 -> "−1 234".
func formatInt(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return dash
	}
	r := math.Round(v)
	neg := r < 0
	digits := strconv.FormatFloat(math.Abs(r), 'f', 0, 64)
	out := groupDigits(digits)
	if neg {
		return minus + out
	}
	return out
}

// formatKZT formats a tenge amount without the currency sign: "7 999".
func formatKZT(v float64) string { return formatInt(v) }

// formatTenge formats a tenge amount with the currency sign: "7 999 ₸".
func formatTenge(v float64) string { return formatInt(v) + nbsp + tenge }

// formatDecimal formats v with a decimal comma. Fixed decimals when
// decimals >= 0 ("68,85"); the shortest exact form when decimals < 0 ("12,5").
func formatDecimal(v float64, decimals int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return dash
	}
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, hasFrac := strings.Cut(s, ".")
	out := groupDigits(intPart)
	if hasFrac {
		out += "," + frac
	}
	if neg {
		out = minus + out
	}
	return out
}

// formatPlainPct formats a configured percentage: 10 -> "10%", 12.5 -> "12,5%".
func formatPlainPct(v float64) string { return formatDecimal(v, -1) + "%" }

// formatSignedPct rounds a profitability figure to an integer percent with an
// explicit sign: "+306%", "−12%", "0%".
func formatSignedPct(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return dash
	}
	r := math.Round(v)
	switch {
	case r > 0:
		return "+" + groupDigits(strconv.FormatFloat(r, 'f', 0, 64)) + "%"
	case r < 0:
		return minus + groupDigits(strconv.FormatFloat(-r, 'f', 0, 64)) + "%"
	default:
		return "0%"
	}
}

// groupDigits inserts a no-break space between thousands of a digit string.
func groupDigits(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var b strings.Builder
	b.Grow(n + n/3)
	first := n % 3
	if first > 0 {
		b.WriteString(digits[:first])
	}
	for i := first; i < n; i += 3 {
		if b.Len() > 0 {
			b.WriteString(nbsp)
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// truncateRunes collapses whitespace and cuts s to at most n runes, ending
// with an ellipsis when something was cut.
func truncateRunes(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}
