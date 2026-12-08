// Package invoice holds every rule this tool applies: how a Philippine sales
// invoice is priced and broken down for VAT, which fields it must carry before
// it may be issued, and how the serial numbers of an authorised series are
// handed out one at a time and never reused.
//
// It is pure: no clock, no files, no network. Callers pass in today's date.
package invoice

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strings"
)

// Money is an amount in centavos. Pesos are never held in a float: 0.1 + 0.2
// is not 0.3 in binary, and an invoice that is one centavo out is a wrong
// invoice.
type Money int64

// Qty is a quantity in thousandths, so 2.5 kg is 2500 and 1 piece is 1000.
type Qty int64

// Percent is a rate in hundredths of a per cent (basis points): 12% is 1200.
type Percent int64

// parseDecimal reads a plain decimal such as "1,250.50" into an integer scaled
// by 10^places. It refuses anything it would have to round or guess at.
func parseDecimal(raw string, places, maxWhole int, what string) (int64, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₱")
	s = strings.ReplaceAll(strings.ReplaceAll(s, ",", ""), " ", "")
	if s == "" {
		return 0, fmt.Errorf("%s is blank", what)
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%s %q is not a plain number", what, raw)
		}
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%s %q has more than %d decimal places", what, raw, places)
	}
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > maxWhole {
		return 0, fmt.Errorf("%s %q is too large", what, raw)
	}
	frac += strings.Repeat("0", places-len(frac))
	var v int64
	for _, r := range whole + frac {
		v = v*10 + int64(r-'0')
	}
	return v, nil
}

// formatDecimal is the inverse of parseDecimal. With trim set it drops
// trailing zeros, so a quantity of 2500 reads "2.5" and 1000 reads "1".
func formatDecimal(v int64, places int, trim bool) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%0*d", places+1, v)
	whole, frac := s[:len(s)-places], s[len(s)-places:]
	if trim {
		frac = strings.TrimRight(frac, "0")
	}
	if frac == "" {
		return sign + whole
	}
	return sign + whole + "." + frac
}

// ParseMoney reads pesos, to the centavo, up to ₱9,999,999,999.99.
func ParseMoney(s string) (Money, error) {
	v, err := parseDecimal(s, 2, 10, "amount")
	return Money(v), err
}

// String is pesos with exactly two decimals and no separators: "1250.50".
func (m Money) String() string { return formatDecimal(int64(m), 2, false) }

// ParseQty reads a quantity with up to three decimals.
func ParseQty(s string) (Qty, error) {
	v, err := parseDecimal(s, 3, 9, "quantity")
	return Qty(v), err
}

func (q Qty) String() string { return formatDecimal(int64(q), 3, true) }

// ParsePercent reads a rate such as "12" or "12.5".
func ParsePercent(s string) (Percent, error) {
	v, err := parseDecimal(s, 2, 3, "rate")
	return Percent(v), err
}

func (p Percent) String() string { return formatDecimal(int64(p), 2, true) }

// On the wire all three travel as decimal strings ("1250.50"), never as JSON
// numbers, so no reader on the way can turn them into a float. A bare JSON
// number is still accepted on the way in, read as its literal text.

func jsonText(b []byte) string {
	s := string(b)
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &s); err != nil {
			return string(b)
		}
	}
	return strings.TrimSpace(s)
}

func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

// UnmarshalJSON treats a blank as nought, because an empty discount box means
// no discount. A blank price also arrives as nought, and Check warns about it.
func (m *Money) UnmarshalJSON(b []byte) error {
	s := jsonText(b)
	if s == "" || s == "null" {
		*m = 0
		return nil
	}
	v, err := ParseMoney(s)
	*m = v
	return err
}

func (q Qty) MarshalJSON() ([]byte, error) { return json.Marshal(q.String()) }

func (q *Qty) UnmarshalJSON(b []byte) error {
	s := jsonText(b)
	if s == "" || s == "null" {
		*q = 0
		return nil
	}
	v, err := ParseQty(s)
	*q = v
	return err
}

func (p Percent) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

func (p *Percent) UnmarshalJSON(b []byte) error {
	s := jsonText(b)
	if s == "" || s == "null" {
		*p = 0
		return nil
	}
	v, err := ParsePercent(s)
	*p = v
	return err
}

// mulDivRound returns a×b÷c rounded half up, for non-negative operands. The
// product is taken in big integers: a quantity in thousandths times a price in
// centavos can pass the range of an int64 long before the answer does.
func mulDivRound(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(2)).Add(n, big.NewInt(c))
	n.Quo(n, new(big.Int).Mul(big.NewInt(2), big.NewInt(c)))
	if !n.IsInt64() {
		return math.MaxInt64 // far past any amount the tool accepts; callers range-check
	}
	return n.Int64()
}
