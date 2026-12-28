package invoice

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Row is one line of the register: a serial number and what became of it.
type Row struct {
	SeriesID   string `json:"seriesId"`
	Title      string `json:"title"`
	Number     int64  `json:"number"`
	NumberText string `json:"numberText"`
	Date       Date   `json:"date"`
	Status     Status `json:"status"`
	Buyer      string `json:"buyer"`
	TotalDue   Money  `json:"totalDue"`
	Reason     string `json:"reason"`
}

// inPeriod treats an empty bound as open.
func inPeriod(d, from, to Date) bool {
	return (from == "" || from <= d) && (to == "" || d <= to)
}

// Rows lists the register, series by series and number by number. An empty
// seriesID means every series.
func (b *Book) Rows(seriesID string, from, to Date) []Row {
	out := []Row{}
	for _, s := range b.Series {
		if seriesID != "" && s.ID != seriesID {
			continue
		}
		for _, e := range b.entries(s.ID) {
			if !inPeriod(e.Date, from, to) {
				continue
			}
			out = append(out, Row{
				SeriesID: s.ID, Title: s.Title, Number: e.Number, NumberText: s.Format(e.Number),
				Date: e.Date, Status: e.Status, Buyer: e.Buyer.Name, TotalDue: e.Totals.TotalDue, Reason: e.Reason,
			})
		}
	}
	return out
}

// Span is the run of numbers one series used inside a period.
type Span struct {
	SeriesID  string `json:"seriesId"`
	Title     string `json:"title"`
	FirstText string `json:"firstText"`
	LastText  string `json:"lastText"`
	Count     int    `json:"count"`
}

// Summary is the sales of a period, as the figures an invoice breaks them
// into. Cancelled and spoiled numbers are counted but add nothing to sales.
type Summary struct {
	From           Date   `json:"from"`
	To             Date   `json:"to"`
	Issued         int    `json:"issued"`
	Cancelled      int    `json:"cancelled"`
	Spoiled        int    `json:"spoiled"`
	VatableSales   Money  `json:"vatableSales"`
	VAT            Money  `json:"vat"`
	ZeroRatedSales Money  `json:"zeroRatedSales"`
	ExemptSales    Money  `json:"exemptSales"`
	NonVATSales    Money  `json:"nonVatSales"` // invoices issued while not VAT-registered
	TotalDue       Money  `json:"totalDue"`
	Spans          []Span `json:"spans"`
}

// Summary adds up the period from..to, both inclusive, by transaction date.
func (b *Book) Summary(from, to Date) Summary {
	out := Summary{From: from, To: to, Spans: []Span{}}
	for _, s := range b.Series {
		span := Span{SeriesID: s.ID, Title: s.Title}
		for _, e := range b.entries(s.ID) {
			if !inPeriod(e.Date, from, to) {
				continue
			}
			if span.Count == 0 {
				span.FirstText = s.Format(e.Number)
			}
			span.LastText = s.Format(e.Number)
			span.Count++
			switch e.Status {
			case Cancelled:
				out.Cancelled++
			case Spoiled:
				out.Spoiled++
			case Issued:
				out.Issued++
				out.VatableSales += e.Totals.VatableSales
				out.VAT += e.Totals.VAT
				out.ZeroRatedSales += e.Totals.ZeroRatedSales
				out.ExemptSales += e.Totals.ExemptSales
				out.TotalDue += e.Totals.TotalDue
				if !e.Seller.VATRegistered {
					out.NonVATSales += e.Totals.TotalDue
				}
			}
		}
		if span.Count > 0 {
			out.Spans = append(out.Spans, span)
		}
	}
	return out
}

// Audit reads the whole book back and reports anything that breaks the rules
// the tool itself enforces. A book only ever written by the tool comes back
// clean; a finding means the data file was edited by hand or damaged.
func (b *Book) Audit() []string {
	out := []string{}
	known := map[string]bool{}
	for i, s := range b.Series {
		known[s.ID] = true
		for _, other := range b.Series[:i] {
			if s.overlaps(other) {
				out = append(out, fmt.Sprintf("Series %s (%s–%s) overlaps the series under authority %s.",
					s.AuthorityNo, s.Format(s.From), s.Format(s.To), other.AuthorityNo))
			}
		}
		want, last := s.From, Date("")
		for _, e := range b.entries(s.ID) {
			name := s.Format(e.Number)
			switch {
			case e.Number < s.From || e.Number > s.To:
				out = append(out, fmt.Sprintf("%s is outside its authorised series %s–%s.", name, s.Format(s.From), s.Format(s.To)))
			case e.Number != want:
				out = append(out, fmt.Sprintf("%s is out of sequence: %s was expected next.", name, s.Format(want)))
			}
			want = e.Number + 1
			if e.Date < last {
				out = append(out, fmt.Sprintf("%s is dated %s, earlier than the number before it (%s).", name, e.Date, last))
			}
			last = e.Date
			if e.Status == Spoiled {
				continue
			}
			amounts, totals := Compute(e.Draft, e.Seller.VATRegistered, e.Totals.VATRate)
			if totals != e.Totals || !slices.Equal(amounts, e.Amounts) {
				out = append(out, fmt.Sprintf("%s: the stored totals do not match its lines.", name))
			}
		}
	}
	for _, e := range b.Entries {
		if !known[e.SeriesID] {
			out = append(out, fmt.Sprintf("Number %d belongs to a series that is no longer registered.", e.Number))
		}
	}
	return out
}

// csvCell stops a spreadsheet reading typed text as a formula: a buyer named
// "=HYPERLINK(...)" must open as text.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// lineOrBlank leaves the withholding columns empty for a number with no
// withholding line, so "no line" is not read as "nought withheld".
func lineOrBlank(m Money, withheld bool) string {
	if !withheld {
		return ""
	}
	return m.String()
}

// WriteCSV writes the register for a period, one row per serial number, with
// the breakdown of each invoice. Cancelled and spoiled numbers are listed with
// nought amounts so the run of numbers in the file has no holes.
func (b *Book) WriteCSV(w io.Writer, from, to Date) error {
	out := csv.NewWriter(w)
	rows := [][]string{{
		"title", "authority_no", "number", "date", "status", "buyer", "buyer_tin", "buyer_address",
		"vatable_sales", "vat", "zero_rated_sales", "vat_exempt_sales", "total_due", "reason",
		"less_creditable_withholding_tax", "net_amount_payable",
	}}
	for _, s := range b.Series {
		for _, e := range b.entries(s.ID) {
			if !inPeriod(e.Date, from, to) {
				continue
			}
			t := e.Totals
			if e.Status != Issued {
				t = Totals{}
			}
			withheld := e.Status == Issued && e.Withholding == WithholdingYes
			rows = append(rows, []string{
				s.Title, csvCell(s.AuthorityNo), csvCell(s.Format(e.Number)), string(e.Date), string(e.Status),
				csvCell(e.Buyer.Name), e.Buyer.TIN, csvCell(e.Buyer.Address),
				t.VatableSales.String(), t.VAT.String(), t.ZeroRatedSales.String(), t.ExemptSales.String(), t.TotalDue.String(),
				csvCell(e.Reason), lineOrBlank(t.CWT, withheld), lineOrBlank(t.NetPayable, withheld),
			})
		}
	}
	if err := out.WriteAll(rows); err != nil {
		return fmt.Errorf("writing the register: %w", err)
	}
	return nil
}
