package invoice

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func at(day string) time.Time {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return t.Add(10 * time.Hour)
}

func atp(from, to int64) Series {
	return Series{Title: "Sales Invoice", Source: SourceATP, Prefix: "si-", From: from, To: to,
		AuthorityNo: "OCN 1AU0000123456", AuthorityDate: "2026-01-05",
		Printer: Printer{Name: "Mabuhay Press", TIN: "111222333000"}}
}

// newBook is a VAT-registered seller with one ATP series of five numbers.
func newBook(t *testing.T) (*Book, Series) {
	t.Helper()
	b := New()
	if err := b.SetSeller(Seller{RegisteredName: " Tindahan ni  Aling Rosa ", TIN: "12345678900000", Address: "12 Mabini St, Quezon City", VATRegistered: true}); err != nil {
		t.Fatal(err)
	}
	s, err := b.AddSeries(atp(101, 105), "2026-03-01")
	if err != nil {
		t.Fatal(err)
	}
	return b, s
}

func sale(t *testing.T, day, price string) Draft {
	t.Helper()
	return Draft{Date: Date(day), PricesIncludeVAT: true, Lines: []Line{line(t, "Cooking oil 1L", "1", price, Vatable)}}
}

func TestSetSeller(t *testing.T) {
	b := New()
	for _, s := range []Seller{
		{TIN: "123456789000", Address: "a"},
		{RegisteredName: "n", TIN: "123456789", Address: "a"},
		{RegisteredName: "n", TIN: "12345", Address: "a"},
		{RegisteredName: "n", TIN: "123456789000"},
	} {
		if b.SetSeller(s) == nil {
			t.Errorf("%+v should be refused", s)
		}
	}
	b, _ = newBook(t)
	if b.Seller.RegisteredName != "Tindahan ni Aling Rosa" || b.Seller.TIN != "123-456-789-00000" {
		t.Errorf("seller was not tidied: %+v", b.Seller)
	}
}

func TestAddSeries(t *testing.T) {
	b, s := newBook(t)
	if s.ID != "s1" || s.Prefix != "SI-" || s.Width != 3 || s.Format(101) != "SI-101" || s.Printer.TIN != "111-222-333-000" {
		t.Errorf("series = %+v", s)
	}
	wide := atp(1, 500)
	wide.Prefix, wide.Width = "", 6
	if got, _ := wide.tidy("2026-03-01"); got.Format(42) != "000042" {
		t.Errorf("Format = %q; want 000042", got.Format(42))
	}

	bad := map[string]func(*Series){
		"unknown title":      func(s *Series) { s.Title = "Official Receipt" },
		"no source":          func(s *Series) { s.Source = "" },
		"prefix characters":  func(s *Series) { s.Prefix = "SI#" },
		"starts at nought":   func(s *Series) { s.From = 0 },
		"ends before start":  func(s *Series) { s.From, s.To = 300, 299 },
		"no authority":       func(s *Series) { s.AuthorityNo = " " },
		"no authority date":  func(s *Series) { s.AuthorityDate = "" },
		"future authority":   func(s *Series) { s.AuthorityDate = "2026-03-02" },
		"printer TIN":        func(s *Series) { s.Printer.TIN = "12" },
		"accreditation date": func(s *Series) { s.Printer.AccreditationDate = "soon" },
	}
	for name, breakIt := range bad {
		s := atp(200, 300)
		breakIt(&s)
		if _, err := b.AddSeries(s, "2026-03-01"); err == nil {
			t.Errorf("%s: the series should be refused", name)
		}
	}
	if len(b.Series) != 1 {
		t.Fatalf("a refused series must not be registered: %d series", len(b.Series))
	}
}

// Two series for the same title and prefix must never be able to print the
// same number.
func TestAddSeriesOverlap(t *testing.T) {
	b, _ := newBook(t)
	for _, r := range [][2]int64{{105, 200}, {1, 101}, {102, 103}, {50, 500}} {
		if _, err := b.AddSeries(atp(r[0], r[1]), "2026-03-01"); err == nil || !strings.Contains(err.Error(), "overlap") {
			t.Errorf("%v overlaps 101–105 and should be refused, got %v", r, err)
		}
	}
	if _, err := b.AddSeries(atp(106, 200), "2026-03-01"); err != nil {
		t.Errorf("the run that follows on is fine: %v", err)
	}
	other := atp(101, 105)
	other.Title = "Service Invoice"
	if _, err := b.AddSeries(other, "2026-03-01"); err != nil {
		t.Errorf("another title has its own numbers: %v", err)
	}
	cas := atp(101, 105)
	cas.Source, cas.Prefix = SourceCAS, "B2-"
	got, err := b.AddSeries(cas, "2026-03-01")
	if err != nil || got.Printer != (Printer{}) {
		t.Errorf("a registered-system series with its own prefix: %+v, %v", got, err)
	}
}

func TestIssueConsecutive(t *testing.T) {
	b, s := newBook(t)
	for i, want := range []string{"SI-101", "SI-102", "SI-103"} {
		p, err := b.Preview(s.ID, sale(t, "2026-03-02", "112.00"), "2026-03-02")
		if err != nil || p.Blocked || p.NumberText != want {
			t.Fatalf("preview %d = %q, blocked %v, %v", i, p.NumberText, p.Blocked, err)
		}
		e, err := b.Issue(s.ID, p.Number, sale(t, "2026-03-02", "112.00"), at("2026-03-02"))
		if err != nil || e.Number != int64(101+i) || e.Status != Issued || e.Totals.VAT != 1200 {
			t.Fatalf("issue %d = %+v, %v", i, e, err)
		}
		if e.Seller != b.Seller || e.RecordedAt == "" {
			t.Errorf("the entry must carry the seller and when it was recorded: %+v", e)
		}
	}
	u := b.Usage(s)
	if u.Used != 3 || u.Remaining != 2 || u.Next != 104 || !u.Low || u.Exhausted {
		t.Errorf("usage = %+v", u)
	}
	if got := b.Audit(); len(got) != 0 {
		t.Errorf("a book the tool wrote must audit clean: %v", got)
	}
}

// The number the caller saw is part of the request. A stale one — a double
// click, a second window — records nothing.
func TestIssueStaleNumber(t *testing.T) {
	b, s := newBook(t)
	if _, err := b.Issue(s.ID, 101, sale(t, "2026-03-02", "10.00"), at("2026-03-02")); err != nil {
		t.Fatal(err)
	}
	for _, expect := range []int64{101, 103, 0} {
		if _, err := b.Issue(s.ID, expect, sale(t, "2026-03-02", "10.00"), at("2026-03-02")); !errors.Is(err, ErrConflict) {
			t.Errorf("expect %d: want ErrConflict, got %v", expect, err)
		}
	}
	if len(b.Entries) != 1 {
		t.Errorf("a refused issue must record nothing: %d entries", len(b.Entries))
	}
}

func TestIssueBlocked(t *testing.T) {
	b, s := newBook(t)
	_, err := b.Issue(s.ID, 101, Draft{Date: "2026-03-02"}, at("2026-03-02"))
	var blocked *BlockedError
	if !errors.As(err, &blocked) || !strings.Contains(blocked.Error(), "at least one line") {
		t.Fatalf("want a BlockedError about the lines, got %v", err)
	}
	if _, err := b.Issue("nope", 1, sale(t, "2026-03-02", "1"), at("2026-03-02")); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown series: %v", err)
	}
	if len(b.Entries) != 0 {
		t.Error("a blocked invoice must take no number")
	}
}

func TestIssueDateOrder(t *testing.T) {
	b, s := newBook(t)
	if _, err := b.Issue(s.ID, 101, sale(t, "2026-03-05", "10.00"), at("2026-03-06")); err != nil {
		t.Fatalf("yesterday's sale entered today is fine: %v", err)
	}
	if _, err := b.Issue(s.ID, 102, sale(t, "2026-03-04", "10.00"), at("2026-03-06")); err == nil || !strings.Contains(err.Error(), "earlier than 2026-03-05") {
		t.Errorf("a date before the previous number must be refused, got %v", err)
	}
	if _, err := b.Issue(s.ID, 102, sale(t, "2026-03-07", "10.00"), at("2026-03-06")); err == nil || !strings.Contains(err.Error(), "future") {
		t.Errorf("a date after today must be refused, got %v", err)
	}
	if _, err := b.Issue(s.ID, 102, sale(t, "2026-03-05", "10.00"), at("2026-03-06")); err != nil {
		t.Errorf("the same day as the previous number is fine: %v", err)
	}
}

func TestSeriesExhausted(t *testing.T) {
	b := New()
	_ = b.SetSeller(goodSeller)
	s, err := b.AddSeries(atp(7, 8), "2026-03-01")
	if err != nil {
		t.Fatal(err)
	}
	for n := int64(7); n <= 8; n++ {
		if _, err := b.Issue(s.ID, n, sale(t, "2026-03-02", "10.00"), at("2026-03-02")); err != nil {
			t.Fatal(err)
		}
	}
	u := b.Usage(s)
	if !u.Exhausted || u.Next != 0 || u.Remaining != 0 {
		t.Errorf("usage = %+v", u)
	}
	p, _ := b.Preview(s.ID, sale(t, "2026-03-02", "10.00"), "2026-03-02")
	if !p.Blocked || !hasFinding(p.Findings, Block, "has been used") {
		t.Errorf("a used-up series must block: %v", p.Findings)
	}
	if _, err := b.Issue(s.ID, 9, sale(t, "2026-03-02", "10.00"), at("2026-03-02")); err == nil {
		t.Error("number 9 is outside the authority and must never be issued")
	}
	if _, err := b.Spoil(s.ID, 9, "2026-03-02", "torn", at("2026-03-02")); err == nil {
		t.Error("nor may it be spoiled")
	}
}

func TestSpoil(t *testing.T) {
	b, s := newBook(t)
	if _, err := b.Spoil(s.ID, 101, "2026-03-02", " ", at("2026-03-02")); err == nil {
		t.Error("a spoiled page needs a reason")
	}
	if _, err := b.Spoil(s.ID, 102, "2026-03-02", "torn", at("2026-03-02")); !errors.Is(err, ErrConflict) {
		t.Errorf("want ErrConflict, got %v", err)
	}
	if _, err := b.Spoil(s.ID, 101, "2026-03-03", "torn", at("2026-03-02")); err == nil {
		t.Error("a spoiled page cannot be dated in the future")
	}
	e, err := b.Spoil(s.ID, 101, "2026-03-02", "Page torn out of the pad", at("2026-03-02"))
	if err != nil || e.Status != Spoiled || e.Number != 101 {
		t.Fatalf("spoil = %+v, %v", e, err)
	}
	next, err := b.Issue(s.ID, 102, sale(t, "2026-03-02", "10.00"), at("2026-03-02"))
	if err != nil || next.Number != 102 {
		t.Fatalf("the number after a spoiled page: %+v, %v", next, err)
	}
	if _, err := b.Cancel(s.ID, 101, "x", "2026-03-02"); err == nil {
		t.Error("a spoiled page cannot be cancelled as if it had been issued")
	}
}

func TestCancel(t *testing.T) {
	b, s := newBook(t)
	if _, err := b.Issue(s.ID, 101, sale(t, "2026-03-02", "112.00"), at("2026-03-02")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Cancel(s.ID, 101, "", "2026-03-03"); err == nil {
		t.Error("a cancellation needs a reason")
	}
	if _, err := b.Cancel(s.ID, 104, "x", "2026-03-03"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unused number: %v", err)
	}
	e, err := b.Cancel(s.ID, 101, "Wrong buyer", "2026-03-03")
	if err != nil || e.Status != Cancelled || e.CancelledOn != "2026-03-03" || e.Totals.TotalDue != 11200 || len(e.Lines) != 1 {
		t.Fatalf("cancel = %+v, %v", e, err)
	}
	if _, err := b.Cancel(s.ID, 101, "again", "2026-03-03"); err == nil {
		t.Error("an invoice is cancelled once")
	}
	// The number stays used: the replacement takes the next one.
	if u := b.Usage(s); u.Next != 102 {
		t.Errorf("next = %d; a cancelled number is never handed out again", u.Next)
	}
	got, series, err := b.Find(s.ID, 101)
	if err != nil || got.Status != Cancelled || got.Reason != "Wrong buyer" || series.ID != s.ID {
		t.Errorf("find = %+v, %v", got, err)
	}
}

func TestRemoveSeries(t *testing.T) {
	b, s := newBook(t)
	extra, _ := b.AddSeries(atp(106, 110), "2026-03-01")
	if err := b.RemoveSeries(extra.ID); err != nil || len(b.Series) != 1 {
		t.Errorf("an unused series can be taken back: %v", err)
	}
	if _, err := b.Issue(s.ID, 101, sale(t, "2026-03-02", "10.00"), at("2026-03-02")); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveSeries(s.ID); err == nil {
		t.Error("a series with used numbers stays on the record")
	}
	if err := b.RemoveSeries("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown series: %v", err)
	}
	// IDs are never reused, even after a removal.
	if again, _ := b.AddSeries(atp(106, 110), "2026-03-01"); again.ID != "s3" {
		t.Errorf("id = %q; want s3", again.ID)
	}
}

// fill issues a month's worth of mixed activity and returns the book.
func fill(t *testing.T) (*Book, Series) {
	t.Helper()
	b, s := newBook(t)
	mixed := Draft{Date: "2026-03-02", PricesIncludeVAT: true, Buyer: Buyer{Name: "=Lakbay Foods"}, Lines: []Line{
		line(t, "Cooking oil 1L", "10", "112.00", Vatable),
		line(t, "Fresh tomatoes, kg", "2.5", "80.00", Exempt),
	}}
	if _, err := b.Issue(s.ID, 101, mixed, at("2026-03-02")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Issue(s.ID, 102, sale(t, "2026-03-10", "560.00"), at("2026-03-10")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Cancel(s.ID, 102, "Wrong amount", "2026-03-10"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Spoil(s.ID, 103, "2026-03-11", "Torn", at("2026-03-11")); err != nil {
		t.Fatal(err)
	}
	zero := Draft{Date: "2026-04-01", Lines: []Line{line(t, "Export service", "1", "5000.00", ZeroRated)}}
	if _, err := b.Issue(s.ID, 104, zero, at("2026-04-01")); err != nil {
		t.Fatal(err)
	}
	return b, s
}

func TestSummary(t *testing.T) {
	b, _ := fill(t)
	march := b.Summary("2026-03-01", "2026-03-31")
	if march.Issued != 1 || march.Cancelled != 1 || march.Spoiled != 1 {
		t.Errorf("counts = %+v", march)
	}
	// Only SI-101 counts: the cancelled ₱560 and the spoiled page add nothing.
	if march.VatableSales != 100000 || march.VAT != 12000 || march.ExemptSales != 20000 || march.ZeroRatedSales != 0 || march.TotalDue != 132000 {
		t.Errorf("march = %+v", march)
	}
	if len(march.Spans) != 1 || march.Spans[0].FirstText != "SI-101" || march.Spans[0].LastText != "SI-103" || march.Spans[0].Count != 3 {
		t.Errorf("spans = %+v", march.Spans)
	}
	all := b.Summary("", "")
	if all.Issued != 2 || all.ZeroRatedSales != 500000 || all.TotalDue != 632000 {
		t.Errorf("all = %+v", all)
	}
	if empty := b.Summary("2025-01-01", "2025-12-31"); empty.Issued != 0 || len(empty.Spans) != 0 {
		t.Errorf("empty = %+v", empty)
	}

	// Sales made while not VAT-registered are kept apart.
	b.Seller.VATRegistered = false
	if _, err := b.Issue("s1", 105, sale(t, "2026-04-02", "300.00"), at("2026-04-02")); err != nil {
		t.Fatal(err)
	}
	if april := b.Summary("2026-04-01", "2026-04-30"); april.NonVATSales != 30000 || april.TotalDue != 530000 || april.VAT != 0 {
		t.Errorf("april = %+v", april)
	}
}

func TestRows(t *testing.T) {
	b, s := fill(t)
	rows := b.Rows(s.ID, "", "")
	if len(rows) != 4 || rows[0].NumberText != "SI-101" || rows[1].Status != Cancelled || rows[2].Status != Spoiled || rows[3].TotalDue != 500000 {
		t.Errorf("rows = %+v", rows)
	}
	if got := b.Rows("", "2026-04-01", ""); len(got) != 1 {
		t.Errorf("from April: %d rows", len(got))
	}
	if got := b.Rows("other", "", ""); len(got) != 0 {
		t.Errorf("another series: %d rows", len(got))
	}
}

func TestWriteCSV(t *testing.T) {
	b, _ := fill(t)
	var out bytes.Buffer
	if err := b.WriteCSV(&out, "2026-03-01", "2026-03-31"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("want a header and three numbers, got %d lines:\n%s", len(lines), out.String())
	}
	if want := "Sales Invoice,OCN 1AU0000123456,SI-101,2026-03-02,issued,'=Lakbay Foods,,,1000.00,120.00,0.00,200.00,1320.00,,,"; lines[1] != want {
		t.Errorf("row 1 = %s\n   want %s", lines[1], want)
	}
	if !strings.Contains(lines[2], "cancelled,,,,0.00,0.00,0.00,0.00,0.00,Wrong amount") {
		t.Errorf("a cancelled number is listed at nought: %s", lines[2])
	}
	if !strings.Contains(lines[3], "SI-103,2026-03-11,spoiled") {
		t.Errorf("a spoiled number is listed: %s", lines[3])
	}
}

// The data file is the book as JSON. What comes back must be what went in,
// and must still audit clean.
func TestBookRoundTripAndAudit(t *testing.T) {
	b, _ := fill(t)
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	back := New()
	if err := json.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	if !bytes.Equal(raw, again) {
		t.Errorf("the book changed on the way through JSON:\n%s\n%s", raw, again)
	}
	if got := back.Audit(); len(got) != 0 {
		t.Errorf("audit = %v", got)
	}

	// Now damage it the ways a hand edit would.
	back.Entries[0].Totals.VAT = 1
	back.Entries[1].Date = "2026-01-01"
	back.Entries[3].Number = 109
	back.Entries = append(back.Entries, Entry{SeriesID: "gone", Number: 5})
	back.Series = append(back.Series, back.Series[0])
	got := strings.Join(back.Audit(), "\n")
	for _, want := range []string{"stored totals do not match", "earlier than the number before it", "outside its authorised series", "no longer registered", "overlaps"} {
		if !strings.Contains(got, want) {
			t.Errorf("audit should report %q, got:\n%s", want, got)
		}
	}
	back.Entries[3].Number = 105
	if got := strings.Join(back.Audit(), "\n"); !strings.Contains(got, "out of sequence: SI-104 was expected") {
		t.Errorf("audit should report the skipped number, got:\n%s", got)
	}
}

func TestWithholdingLine(t *testing.T) {
	b, s := newBook(t)
	// ₱11,200.00 with VAT inside: ₱10,000.00 net of VAT.
	draft := func(day string, w Withholding, rate string) Draft {
		d := sale(t, day, "11200.00")
		d.Withholding = w
		if rate != "" {
			r, err := ParsePercent(rate)
			if err != nil {
				t.Fatal(err)
			}
			d.CWTRate = r
		}
		return d
	}

	// The last day of the old rule asks nothing; the first day of the new one does.
	old, err := b.Issue(s.ID, 101, draft("2026-10-15", "", ""), at("2026-12-28"))
	if err != nil || old.Totals.CWT != 0 || old.Totals.NetPayable != 0 {
		t.Fatalf("15 October: %+v %v", old.Totals, err)
	}
	p, _ := b.Preview(s.ID, draft("2026-10-16", "", ""), "2026-12-28")
	if !p.Blocked || !hasFinding(p.Findings, Block, "withholds") {
		t.Errorf("16 October without an answer must block: %+v", p.Findings)
	}
	for _, rate := range []string{"", "0", "51"} {
		if p, _ := b.Preview(s.ID, draft("2026-10-16", WithholdingYes, rate), "2026-12-28"); !p.Blocked {
			t.Errorf("yes at a rate of %q was accepted", rate)
		}
	}
	if p, _ := b.Preview(s.ID, draft("2026-10-16", "maybe", ""), "2026-12-28"); !p.Blocked {
		t.Error("an unknown answer was accepted")
	}

	no, err := b.Issue(s.ID, 102, draft("2026-10-16", WithholdingNo, "2"), at("2026-12-28"))
	if err != nil || no.Totals.CWT != 0 || no.CWTRate != 0 {
		t.Fatalf("no: %+v rate %v %v", no.Totals, no.CWTRate, err)
	}
	// 2% of ₱10,000.00 is ₱200.00; the buyer hands over ₱11,000.00.
	yes, err := b.Issue(s.ID, 103, draft("2026-10-16", WithholdingYes, "2"), at("2026-12-28"))
	if err != nil || yes.Totals.TotalDue != 1120000 || yes.Totals.CWT != 20000 || yes.Totals.NetPayable != 1100000 {
		t.Fatalf("yes: %+v %v", yes.Totals, err)
	}
	// 1.5% of ₱333.33 net is 4.99995, rounded half up once to ₱5.00.
	ex := Draft{Date: "2026-10-16", Withholding: WithholdingYes, CWTRate: 150, Lines: []Line{line(t, "Repair", "1", "333.33", Vatable)}}
	if _, tot := Compute(ex, true, 1200); tot.CWT != 500 || tot.NetPayable != tot.TotalDue-500 {
		t.Errorf("rounding: %+v", tot)
	}
	// A non-VAT seller's base is the whole total.
	if _, tot := Compute(Draft{Withholding: WithholdingYes, CWTRate: 100, Lines: []Line{line(t, "Repair", "1", "1000", "")}}, false, 1200); tot.CWT != 1000 {
		t.Errorf("non-VAT: %+v", tot)
	}

	if a := b.Audit(); len(a) != 0 {
		t.Errorf("audit: %v", a)
	}
	var out bytes.Buffer
	if err := b.WriteCSV(&out, "", ""); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(out.String()), "\n")
	if !strings.HasSuffix(rows[0], ",less_creditable_withholding_tax,net_amount_payable") ||
		!strings.HasSuffix(rows[1], ",,") || !strings.HasSuffix(rows[2], ",,") || !strings.HasSuffix(rows[3], ",200.00,11000.00") {
		t.Errorf("csv:\n%s", out.String())
	}
}

// An entry written by the version published before 22 December 2026, dated
// after the rule began: it opens, keeps its figures, audits clean and is
// saved back without new fields.
func TestEntrySavedBeforeTheWithholdingLine(t *testing.T) {
	const saved = `{"seriesId":"s1","number":101,"status":"issued","seller":{"registeredName":"Rosa","tradeName":"","tin":"123-456-789-000","address":"QC","vatRegistered":true},
"amounts":["11200.00"],"totals":{"vatableSales":"10000.00","vat":"1200.00","zeroRatedSales":"0.00","exemptSales":"0.00","totalDue":"11200.00","vatRate":"12"},
"reason":"","cancelledOn":"","recordedAt":"2026-11-03T10:00:00Z","date":"2026-11-03","buyer":{"name":"","tin":"","address":"","vatRegistered":false},
"terms":"","pricesIncludeVat":true,"lines":[{"description":"Oil","unit":"","qty":"1","unitPrice":"11200.00","discount":"0.00","category":"vatable"}],"note":""}`
	var e Entry
	if err := json.Unmarshal([]byte(saved), &e); err != nil {
		t.Fatal(err)
	}
	if e.Totals.TotalDue != 1120000 || e.Totals.CWT != 0 || e.Withholding != "" {
		t.Errorf("the saved entry changed: %+v", e)
	}
	b, s := newBook(t)
	e.SeriesID = s.ID
	b.Entries = append(b.Entries, e)
	if a := b.Audit(); len(a) != 0 {
		t.Errorf("an old entry must audit clean: %v", a)
	}
	raw, err := json.Marshal(e)
	if err != nil || strings.Contains(string(raw), "cwt") || strings.Contains(string(raw), "withholding") || strings.Contains(string(raw), "netPayable") {
		t.Errorf("saving it again must not add fields: %s %v", raw, err)
	}
}
