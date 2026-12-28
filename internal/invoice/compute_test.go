package invoice

import (
	"strings"
	"testing"
)

func money(t *testing.T, s string) Money {
	t.Helper()
	m, err := ParseMoney(s)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func line(t *testing.T, desc, qty, price string, cat Category) Line {
	t.Helper()
	q, err := ParseQty(qty)
	if err != nil {
		t.Fatal(err)
	}
	return Line{Description: desc, Qty: q, UnitPrice: money(t, price), Category: cat}
}

func wantTotals(t *testing.T, got Totals, vatable, vat, zero, exempt, due string) {
	t.Helper()
	want := Totals{VatableSales: money(t, vatable), VAT: money(t, vat), ZeroRatedSales: money(t, zero),
		ExemptSales: money(t, exempt), TotalDue: money(t, due), VATRate: got.VATRate}
	if got != want {
		t.Errorf("totals = vatable %s, VAT %s, zero %s, exempt %s, due %s; want %s, %s, %s, %s, %s",
			got.VatableSales, got.VAT, got.ZeroRatedSales, got.ExemptSales, got.TotalDue, vatable, vat, zero, exempt, due)
	}
}

func TestComputeInclusive(t *testing.T) {
	// The worked example in the README and on the explainer page.
	d := Draft{PricesIncludeVAT: true, Lines: []Line{
		line(t, "Cooking oil 1L", "10", "112.00", Vatable),
		line(t, "Fresh tomatoes, kg", "2.5", "80.00", Exempt),
	}}
	amounts, got := Compute(d, true, 1200)
	if amounts[0] != 112000 || amounts[1] != 20000 {
		t.Errorf("amounts = %v", amounts)
	}
	wantTotals(t, got, "1000.00", "120.00", "0.00", "200.00", "1320.00")
}

func TestComputeInclusiveRounds(t *testing.T) {
	// ₱100.00 with VAT inside: 100 × 12 ÷ 112 = 10.714… → ₱10.71, leaving ₱89.29.
	_, got := Compute(Draft{PricesIncludeVAT: true, Lines: []Line{line(t, "x", "1", "100.00", Vatable)}}, true, 1200)
	wantTotals(t, got, "89.29", "10.71", "0.00", "0.00", "100.00")
}

func TestComputeExclusive(t *testing.T) {
	d := Draft{Lines: []Line{
		line(t, "Design work, hours", "7.5", "850.00", Vatable),
		line(t, "Export service", "1", "5000.00", ZeroRated),
	}}
	_, got := Compute(d, true, 1200)
	wantTotals(t, got, "6375.00", "765.00", "5000.00", "0.00", "12140.00")
}

// VAT is worked once on the taxable sum. Three lines of ₱0.99 exclusive would
// give 3 × ₱0.12 = ₱0.36 line by line, but 12% of ₱2.97 is ₱0.3564 → ₱0.36;
// three of ₱0.04 would give nought line by line against ₱0.01 on the sum.
func TestComputeVATOnTheSum(t *testing.T) {
	d := Draft{Lines: []Line{line(t, "a", "1", "0.04", Vatable), line(t, "b", "1", "0.04", Vatable), line(t, "c", "1", "0.04", Vatable)}}
	_, got := Compute(d, true, 1200)
	wantTotals(t, got, "0.12", "0.01", "0.00", "0.00", "0.13")
}

func TestComputeDiscountAndFractions(t *testing.T) {
	l := line(t, "Rice, kg", "0.333", "10.00", Vatable)  // 3.33
	l2 := line(t, "Sugar, kg", "1.005", "1.00", Vatable) // 1.005 → 1.01, half rounds up
	l3 := line(t, "Soap", "3", "50.00", Vatable)
	l3.Discount = money(t, "15.00")
	amounts, got := Compute(Draft{PricesIncludeVAT: true, Lines: []Line{l, l2, l3}}, true, 1200)
	if amounts[0] != 333 || amounts[1] != 101 || amounts[2] != 13500 {
		t.Errorf("amounts = %v; want [333 101 13500]", amounts)
	}
	if got.TotalDue != 13934 || got.VatableSales+got.VAT != got.TotalDue {
		t.Errorf("total = %s, parts %s + %s", got.TotalDue, got.VatableSales, got.VAT)
	}
}

func TestComputeNonVAT(t *testing.T) {
	d := Draft{PricesIncludeVAT: true, Lines: []Line{line(t, "Haircut", "1", "250.00", Vatable), line(t, "Shave", "1", "100.00", Exempt)}}
	_, got := Compute(d, false, 1200)
	if got != (Totals{TotalDue: 35000}) {
		t.Errorf("a non-VAT seller's invoice shows only the total: got %+v", got)
	}
}

func TestComputeOtherRate(t *testing.T) {
	_, got := Compute(Draft{Lines: []Line{line(t, "x", "1", "200.00", Vatable)}}, true, 1250)
	wantTotals(t, got, "200.00", "25.00", "0.00", "0.00", "225.00")
}

func TestLineAmountRefusesNonsense(t *testing.T) {
	big := line(t, "x", "999999999", "9999999999.99", Vatable)
	if _, ok := lineAmount(big); ok {
		t.Error("a line past the largest amount must not be priced")
	}
	over := line(t, "x", "1", "10.00", Vatable)
	over.Discount = 1001
	if _, ok := lineAmount(over); ok {
		t.Error("a discount larger than the line must not be priced")
	}
	amounts, _ := Compute(Draft{Lines: []Line{big, over}}, true, 1200)
	if amounts[0] != 0 || amounts[1] != 0 {
		t.Errorf("unpriceable lines must come to nought, got %v", amounts)
	}
}

var goodSeller = Seller{RegisteredName: "Tindahan ni Aling Rosa", TIN: "123-456-789-00000", Address: "12 Mabini St, Quezon City", VATRegistered: true}

func blocks(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		if f.Level == Block {
			out = append(out, f.Field+": "+f.Message)
		}
	}
	return out
}

func hasFinding(fs []Finding, level Level, fragment string) bool {
	for _, f := range fs {
		if f.Level == level && strings.Contains(f.Message, fragment) {
			return true
		}
	}
	return false
}

func TestPrepareCleanDraft(t *testing.T) {
	d := Draft{Date: "2026-03-02", PricesIncludeVAT: true, Lines: []Line{line(t, "  Cooking   oil 1L ", "10", "112.00", "")}}
	p := Prepare(goodSeller, DefaultParams(), d)
	if b := blocks(p.Findings); len(b) > 0 {
		t.Fatalf("a complete draft was blocked: %v", b)
	}
	if p.Draft.Lines[0].Description != "Cooking oil 1L" || p.Draft.Lines[0].Category != Vatable {
		t.Errorf("the line was not tidied: %+v", p.Draft.Lines[0])
	}
	if p.Totals.TotalDue != 112000 || p.Totals.VAT != 12000 {
		t.Errorf("totals = %+v", p.Totals)
	}
}

func TestPrepareMandatoryFields(t *testing.T) {
	ok := line(t, "Item", "1", "10.00", Vatable)
	cases := []struct {
		name   string
		seller Seller
		draft  Draft
		want   string
	}{
		{"no seller name", Seller{TIN: "123-456-789-000", Address: "a"}, Draft{Date: "2026-03-02", Lines: []Line{ok}}, "registered name"},
		{"no seller TIN", Seller{RegisteredName: "n", Address: "a"}, Draft{Date: "2026-03-02", Lines: []Line{ok}}, "TIN is not set"},
		{"no branch code", Seller{RegisteredName: "n", TIN: "123-456-789", Address: "a"}, Draft{Date: "2026-03-02", Lines: []Line{ok}}, "branch code"},
		{"no seller address", Seller{RegisteredName: "n", TIN: "123-456-789-000"}, Draft{Date: "2026-03-02", Lines: []Line{ok}}, "address"},
		{"no date", goodSeller, Draft{Lines: []Line{ok}}, "date of the transaction"},
		{"impossible date", goodSeller, Draft{Date: "2026-02-30", Lines: []Line{ok}}, "date of the transaction"},
		{"no lines", goodSeller, Draft{Date: "2026-03-02"}, "at least one line"},
		{"no description", goodSeller, Draft{Date: "2026-03-02", Lines: []Line{line(t, " ", "1", "10.00", Vatable)}}, "no description"},
		{"no quantity", goodSeller, Draft{Date: "2026-03-02", Lines: []Line{line(t, "Item", "0", "10.00", Vatable)}}, "no quantity"},
		{"bad category", goodSeller, Draft{Date: "2026-03-02", Lines: []Line{line(t, "Item", "1", "10.00", "reduced")}}, "unknown VAT category"},
		{"bad buyer TIN", goodSeller, Draft{Date: "2026-03-02", Buyer: Buyer{TIN: "12-34"}, Lines: []Line{ok}}, "Buyer's TIN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := Prepare(c.seller, DefaultParams(), c.draft)
			if !Blocked(p.Findings) || !hasFinding(p.Findings, Block, c.want) {
				t.Errorf("want a block mentioning %q, got %v", c.want, p.Findings)
			}
		})
	}
}

// NIRC Sec. 113(B)(4): the buyer's name, address and TIN are required on a
// sale of ₱1,000 or more to a VAT-registered buyer — at the threshold, not
// one centavo under it, and not for a buyer who is not VAT-registered.
func TestPrepareBuyerDetailThreshold(t *testing.T) {
	full := Buyer{Name: "Lakbay Foods Corp.", TIN: "987654321000", Address: "Pasig City", VATRegistered: true}
	cases := []struct {
		name    string
		price   string
		buyer   Buyer
		seller  Seller
		blocked bool
	}{
		{"under the threshold, no details", "999.99", Buyer{VATRegistered: true}, goodSeller, false},
		{"at the threshold, no details", "1000.00", Buyer{VATRegistered: true}, goodSeller, true},
		{"at the threshold, name only", "1000.00", Buyer{Name: "Lakbay", VATRegistered: true}, goodSeller, true},
		{"at the threshold, all details", "1000.00", full, goodSeller, false},
		{"over, buyer not VAT-registered", "50000.00", Buyer{}, goodSeller, false},
		{"over, seller not VAT-registered", "50000.00", Buyer{VATRegistered: true},
			Seller{RegisteredName: "n", TIN: "123-456-789-000", Address: "a"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := Draft{Date: "2026-03-02", PricesIncludeVAT: true, Buyer: c.buyer, Lines: []Line{line(t, "Item", "1", c.price, Vatable)}}
			p := Prepare(c.seller, DefaultParams(), d)
			if Blocked(p.Findings) != c.blocked {
				t.Errorf("blocked = %v, want %v: %v", !c.blocked, c.blocked, p.Findings)
			}
			if c.blocked && !hasFinding(p.Findings, Block, "Missing:") {
				t.Errorf("the block should list what is missing: %v", p.Findings)
			}
		})
	}
	// The threshold is the owner's to change.
	params := DefaultParams()
	params.BuyerDetailThreshold = 200000
	d := Draft{Date: "2026-03-02", Buyer: Buyer{VATRegistered: true}, PricesIncludeVAT: true, Lines: []Line{line(t, "Item", "1", "1500.00", Vatable)}}
	if p := Prepare(goodSeller, params, d); Blocked(p.Findings) {
		t.Errorf("₱1,500 is under an edited ₱2,000 threshold: %v", p.Findings)
	}
}

func TestPrepareNotes(t *testing.T) {
	nonVAT := Seller{RegisteredName: "n", TIN: "123-456-789-000", Address: "a"}
	small := Draft{Date: "2026-03-02", Lines: []Line{line(t, "Item", "1", "499.99", Exempt)}}
	p := Prepare(nonVAT, DefaultParams(), small)
	if Blocked(p.Findings) || !hasFinding(p.Findings, Info, "under ₱500.00") {
		t.Errorf("a non-VAT sale under ₱500 gets a note, not a block: %v", p.Findings)
	}
	if p.Draft.Lines[0].Category != "" {
		t.Error("a non-VAT seller's lines carry no VAT category")
	}
	small.Lines[0].UnitPrice = 50000
	if p := Prepare(nonVAT, DefaultParams(), small); hasFinding(p.Findings, Info, "under ₱") {
		t.Error("₱500.00 is not under the threshold")
	}
	if p := Prepare(goodSeller, DefaultParams(), small); hasFinding(p.Findings, Info, "under ₱") {
		t.Error("a VAT-registered seller invoices every sale, whatever the amount")
	}

	mixed := Draft{Date: "2026-03-02", Lines: []Line{line(t, "a", "1", "10.00", Exempt), line(t, "b", "1", "10.00", ZeroRated), line(t, "c", "1", "0", Vatable)}}
	p = Prepare(goodSeller, DefaultParams(), mixed)
	if !hasFinding(p.Findings, Info, "VAT-EXEMPT SALE") || !hasFinding(p.Findings, Info, "ZERO-RATED SALE") || !hasFinding(p.Findings, Warn, "unit price of nought") {
		t.Errorf("findings = %v", p.Findings)
	}
}

func TestPrepareTooManyLines(t *testing.T) {
	d := Draft{Date: "2026-03-02"}
	for range maxLines + 1 {
		d.Lines = append(d.Lines, line(t, "Item", "1", "1.00", Vatable))
	}
	p := Prepare(goodSeller, DefaultParams(), d)
	if !Blocked(p.Findings) || len(p.Draft.Lines) != maxLines {
		t.Errorf("an over-long invoice must be blocked and cut: %d lines, %v", len(p.Draft.Lines), blocks(p.Findings))
	}
}

func TestParamsValidate(t *testing.T) {
	if err := DefaultParams().Validate(); err != nil {
		t.Errorf("the shipped figures must be valid: %v", err)
	}
	for _, p := range []Params{{VATRate: 0}, {VATRate: 120000}, {VATRate: 1200, LowStock: -1}} {
		if p.Validate() == nil {
			t.Errorf("%+v should be refused", p)
		}
	}
}
