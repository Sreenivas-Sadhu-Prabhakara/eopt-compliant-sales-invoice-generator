package invoice

import (
	"encoding/json"
	"testing"
)

func TestParseMoney(t *testing.T) {
	good := map[string]Money{
		"0": 0, "1": 100, "1.5": 150, "1.50": 150, "0.05": 5, ".5": 50,
		"1,250.50": 125050, "₱1,250.50": 125050, " 12 ": 1200, "9999999999.99": 999999999999,
		"007": 700,
	}
	for in, want := range good {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", " ", "abc", "-5", "1.005", "1e3", "1.2.3", "10000000000", "12,5x"} {
		if got, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) = %d; want an error", in, got)
		}
	}
}

func TestMoneyString(t *testing.T) {
	for in, want := range map[Money]string{0: "0.00", 5: "0.05", 150: "1.50", 125050: "1250.50", -5: "-0.05"} {
		if got := in.String(); got != want {
			t.Errorf("Money(%d).String() = %q; want %q", int64(in), got, want)
		}
	}
}

func TestQtyAndPercent(t *testing.T) {
	if q, err := ParseQty("2.5"); err != nil || q != 2500 || q.String() != "2.5" {
		t.Errorf("ParseQty(2.5) = %d %v %q", q, err, q.String())
	}
	if q, _ := ParseQty("3"); q.String() != "3" {
		t.Errorf("a whole quantity prints as %q; want 3", q.String())
	}
	if _, err := ParseQty("1.2345"); err == nil {
		t.Error("a quantity with four decimals must be refused, not rounded")
	}
	if p, err := ParsePercent("12"); err != nil || p != 1200 || p.String() != "12" {
		t.Errorf("ParsePercent(12) = %d %v %q", p, err, p.String())
	}
	if p, _ := ParsePercent("12.5"); p != 1250 || p.String() != "12.5" {
		t.Errorf("ParsePercent(12.5) = %d %q", p, p.String())
	}
}

// Money crosses the wire as a decimal string and must come back to the same
// centavo, whether it was sent quoted or as a bare JSON number.
func TestMoneyJSON(t *testing.T) {
	raw, err := json.Marshal(struct {
		A Money   `json:"a"`
		Q Qty     `json:"q"`
		P Percent `json:"p"`
	}{125050, 2500, 1200})
	if err != nil || string(raw) != `{"a":"1250.50","q":"2.5","p":"12"}` {
		t.Fatalf("marshal = %s, %v", raw, err)
	}
	var back struct {
		A, B, C Money
		Q       Qty
	}
	if err := json.Unmarshal([]byte(`{"A":"1250.50","B":1250.5,"C":"","Q":"0.125"}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.A != 125050 || back.B != 125050 || back.C != 0 || back.Q != 125 {
		t.Errorf("unmarshal = %+v", back)
	}
	if err := json.Unmarshal([]byte(`{"A":"12.345"}`), &back); err == nil {
		t.Error("a third decimal place must be refused")
	}
	if err := json.Unmarshal([]byte(`{"A":1e3}`), &back); err == nil {
		t.Error("exponent notation must be refused")
	}
}

func TestMulDivRound(t *testing.T) {
	cases := []struct{ a, b, c, want int64 }{
		{10000, 1200, 11200, 1071},   // ₱100.00 inclusive → ₱10.71 VAT (10.714…)
		{112000, 1200, 11200, 12000}, // exact
		{5, 1, 2, 3},                 // 2.5 rounds up
		{3, 1, 2, 2},                 // 1.5 rounds up
		{333, 1000, 1000, 333},
		{1, 1, 3, 0},
		{999_999_999_999, 999_999_999_000, 1000, 9223372036854775807}, // saturates instead of wrapping
	}
	for _, c := range cases {
		if got := mulDivRound(c.a, c.b, c.c); got != c.want {
			t.Errorf("mulDivRound(%d,%d,%d) = %d; want %d", c.a, c.b, c.c, got, c.want)
		}
	}
}

func TestNormaliseTIN(t *testing.T) {
	good := map[string]string{
		"":                  "",
		"123456789":         "123-456-789",
		"123-456-789-000":   "123-456-789-000",
		"123 456 789 00001": "123-456-789-00001",
		"12345678900000":    "123-456-789-00000",
	}
	for in, want := range good {
		if got, err := NormaliseTIN(in); err != nil || got != want {
			t.Errorf("NormaliseTIN(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"12345678", "1234567890", "123-456-789-0000", "12345678A", "123.456.789"} {
		if got, err := NormaliseTIN(in); err == nil {
			t.Errorf("NormaliseTIN(%q) = %q; want an error", in, got)
		}
	}
	if tinHasBranch("123-456-789") || !tinHasBranch("123-456-789-000") {
		t.Error("tinHasBranch is wrong about which TIN carries a branch code")
	}
}

func TestDateValid(t *testing.T) {
	for d, want := range map[Date]bool{"2026-02-28": true, "2026-02-30": false, "": false, "28/02/2026": false, "2024-02-29": true} {
		if d.Valid() != want {
			t.Errorf("Date(%q).Valid() = %v; want %v", d, !want, want)
		}
	}
}
