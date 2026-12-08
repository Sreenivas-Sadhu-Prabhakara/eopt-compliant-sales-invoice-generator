package invoice

import (
	"errors"
	"fmt"
	"time"
)

// Status is what became of a serial number. Every number that leaves the
// series gets one, and none is ever handed out twice.
type Status string

const (
	Issued    Status = "issued"
	Cancelled Status = "cancelled" // issued, then voided; the number stays used
	Spoiled   Status = "spoiled"   // a page wasted before any sale was written on it
)

// Entry is one serial number of one series and what it was used for. An entry
// is written once. The only change it ever sees is being cancelled.
type Entry struct {
	SeriesID    string  `json:"seriesId"`
	Number      int64   `json:"number"`
	Status      Status  `json:"status"`
	Seller      Seller  `json:"seller"` // as registered on the day, so a reprint never changes
	Amounts     []Money `json:"amounts"`
	Totals      Totals  `json:"totals"`
	Reason      string  `json:"reason"`
	CancelledOn Date    `json:"cancelledOn"`
	RecordedAt  string  `json:"recordedAt"`
	Draft
}

// Book is everything the tool keeps: the seller, the figures the rules turn
// on, the authorised series and every number used from them.
type Book struct {
	Seller       Seller   `json:"seller"`
	Params       Params   `json:"params"`
	Series       []Series `json:"series"`
	Entries      []Entry  `json:"entries"`
	NextSeriesID int      `json:"nextSeriesId"`
}

// New is an empty book at the published figures.
func New() *Book {
	return &Book{Params: DefaultParams(), Series: []Series{}, Entries: []Entry{}, NextSeriesID: 1}
}

var (
	// ErrNotFound: no such series or number.
	ErrNotFound = errors.New("not found")
	// ErrConflict: the number the caller expected is not the next one, so
	// something else was recorded in between.
	ErrConflict = errors.New("the next serial number has moved on")
)

// BlockedError carries the findings that stopped an invoice being issued.
type BlockedError struct{ Findings []Finding }

func (e *BlockedError) Error() string {
	for _, f := range e.Findings {
		if f.Level == Block {
			return f.Message
		}
	}
	return "the invoice cannot be issued"
}

// SetSeller replaces the business details. Invoices already issued keep the
// details they were issued under.
func (b *Book) SetSeller(s Seller) error {
	s.RegisteredName = clip(s.RegisteredName, maxText)
	s.TradeName = clip(s.TradeName, maxText)
	s.Address = clip(s.Address, maxText)
	if s.RegisteredName == "" {
		return errors.New("type the name the business is registered under with the BIR")
	}
	tin, err := NormaliseTIN(s.TIN)
	if err != nil {
		return err
	}
	if !tinHasBranch(tin) {
		return errors.New("type the TIN with its branch code, as on your Certificate of Registration: nine digits, then the three or five digits of the branch code")
	}
	if s.Address == "" {
		return errors.New("type the registered business address")
	}
	s.TIN = tin
	b.Seller = s
	return nil
}

// SetParams replaces the editable figures.
func (b *Book) SetParams(p Params) error {
	if err := p.Validate(); err != nil {
		return err
	}
	b.Params = p
	return nil
}

func (b *Book) series(id string) (Series, bool) {
	for _, s := range b.Series {
		if s.ID == id {
			return s, true
		}
	}
	return Series{}, false
}

// entries returns the entries of one series, in the order they were recorded.
func (b *Book) entries(id string) []*Entry {
	var out []*Entry
	for i := range b.Entries {
		if b.Entries[i].SeriesID == id {
			out = append(out, &b.Entries[i])
		}
	}
	return out
}

// AddSeries registers a new authorised run of numbers. It refuses a run that
// shares any number with one already registered for the same title and prefix.
func (b *Book) AddSeries(s Series, today Date) (Series, error) {
	s, err := s.tidy(today)
	if err != nil {
		return Series{}, err
	}
	for _, other := range b.Series {
		if s.overlaps(other) {
			return Series{}, fmt.Errorf("numbers %s to %s overlap the %s series already registered under authority %s (%s to %s)",
				s.Format(s.From), s.Format(s.To), other.Title, other.AuthorityNo, other.Format(other.From), other.Format(other.To))
		}
	}
	s.ID = fmt.Sprintf("s%d", b.NextSeriesID)
	s.AddedOn = today
	b.NextSeriesID++
	b.Series = append(b.Series, s)
	return s, nil
}

// RemoveSeries takes back a series registered by mistake. Once a single
// number has been used the series is part of the record and stays.
func (b *Book) RemoveSeries(id string) error {
	for i, s := range b.Series {
		if s.ID != id {
			continue
		}
		if len(b.entries(id)) > 0 {
			return errors.New("numbers from this series have been used, so it stays on the record")
		}
		b.Series = append(b.Series[:i], b.Series[i+1:]...)
		return nil
	}
	return ErrNotFound
}

// Usage works out the counters of one series.
func (b *Book) Usage(s Series) Usage {
	used := int64(len(b.entries(s.ID)))
	u := Usage{Series: s, Used: used, Remaining: s.Size() - used}
	u.FirstText, u.LastText = s.Format(s.From), s.Format(s.To)
	if u.Remaining <= 0 {
		u.Remaining, u.Exhausted = 0, true
		return u
	}
	u.Next = s.From + used
	u.NextText = s.Format(u.Next)
	u.Low = u.Remaining <= b.Params.LowStock
	return u
}

// Usages is Usage for every series, in the order they were registered.
func (b *Book) Usages() []Usage {
	out := make([]Usage, 0, len(b.Series))
	for _, s := range b.Series {
		out = append(out, b.Usage(s))
	}
	return out
}

// Preview is a draft checked against a series, with the number it would take.
type Preview struct {
	Prepared
	Number     int64  `json:"number"`
	NumberText string `json:"numberText"`
	Blocked    bool   `json:"blocked"`
}

// dateFindings are the checks that need the series: a number is dated no later
// than today and no earlier than the number before it, so the series reads in
// date order from first page to last.
func (b *Book) dateFindings(seriesID string, date, today Date) []Finding {
	if !date.Valid() {
		return nil
	}
	var fs []Finding
	if today < date {
		fs = append(fs, Finding{Level: Block, Field: "date", Basis: BasisControl,
			Message: fmt.Sprintf("The date %s is in the future. An invoice is dated the day of the transaction.", date)})
	}
	if es := b.entries(seriesID); len(es) > 0 {
		if last := es[len(es)-1]; date < last.Date {
			s, _ := b.series(seriesID)
			fs = append(fs, Finding{Level: Block, Field: "date", Basis: BasisControl,
				Message: fmt.Sprintf("The date %s is earlier than %s, the date on %s, the number before this one. Numbers are used in date order.",
					date, last.Date, s.Format(last.Number))})
		}
	}
	return fs
}

// Preview prices and checks a draft against a series without recording it.
func (b *Book) Preview(seriesID string, d Draft, today Date) (Preview, error) {
	s, ok := b.series(seriesID)
	if !ok {
		return Preview{}, fmt.Errorf("series: %w", ErrNotFound)
	}
	p := Preview{Prepared: Prepare(b.Seller, b.Params, d)}
	p.Findings = append(p.Findings, b.dateFindings(seriesID, p.Draft.Date, today)...)
	u := b.Usage(s)
	if u.Exhausted {
		p.Findings = append(p.Findings, Finding{Level: Block, Field: "series", Basis: BasisControl,
			Message: fmt.Sprintf("Every number of this series, %s to %s, has been used. Register the next authorised series before issuing.", u.FirstText, u.LastText)})
	} else {
		p.Number, p.NumberText = u.Next, u.NextText
		if u.Low {
			p.Findings = append(p.Findings, Finding{Level: Warn, Field: "series", Basis: BasisControl,
				Message: fmt.Sprintf("Only %d numbers are left in this series. Arrange the next one before it runs out.", u.Remaining)})
		}
	}
	if p.Findings == nil {
		p.Findings = []Finding{}
	}
	p.Blocked = Blocked(p.Findings)
	return p, nil
}

// Issue records a draft as the next number of a series. expect is the number
// the caller was shown: if anything else has taken it since, nothing is
// recorded, so a second click or a second window cannot issue twice.
func (b *Book) Issue(seriesID string, expect int64, d Draft, now time.Time) (Entry, error) {
	p, err := b.Preview(seriesID, d, DateOf(now))
	if err != nil {
		return Entry{}, err
	}
	if p.Blocked {
		return Entry{}, &BlockedError{Findings: p.Findings}
	}
	if p.Number != expect {
		return Entry{}, ErrConflict
	}
	e := Entry{
		SeriesID: seriesID, Number: p.Number, Status: Issued,
		Seller: b.Seller, Amounts: p.Amounts, Totals: p.Totals,
		RecordedAt: now.Format(time.RFC3339), Draft: p.Draft,
	}
	b.Entries = append(b.Entries, e)
	return e, nil
}

// Spoil uses up the next number without a sale: a page torn, misprinted or
// written wrongly before it was handed over. The number is recorded so the
// series has no unexplained hole.
func (b *Book) Spoil(seriesID string, expect int64, date Date, reason string, now time.Time) (Entry, error) {
	s, ok := b.series(seriesID)
	if !ok {
		return Entry{}, fmt.Errorf("series: %w", ErrNotFound)
	}
	reason = clip(reason, maxText)
	if reason == "" {
		return Entry{}, errors.New("say what happened to the page, so the gap is explained")
	}
	if !date.Valid() {
		return Entry{}, errors.New("the date is missing or is not a real date")
	}
	if fs := b.dateFindings(seriesID, date, DateOf(now)); len(fs) > 0 {
		return Entry{}, errors.New(fs[0].Message)
	}
	u := b.Usage(s)
	if u.Exhausted {
		return Entry{}, errors.New("every number of this series has been used")
	}
	if u.Next != expect {
		return Entry{}, ErrConflict
	}
	e := Entry{
		SeriesID: seriesID, Number: u.Next, Status: Spoiled, Seller: b.Seller, Amounts: []Money{},
		Reason: reason, RecordedAt: now.Format(time.RFC3339), Draft: Draft{Date: date, Lines: []Line{}},
	}
	b.Entries = append(b.Entries, e)
	return e, nil
}

// Find returns one entry and the series it belongs to.
func (b *Book) Find(seriesID string, number int64) (Entry, Series, error) {
	s, ok := b.series(seriesID)
	if !ok {
		return Entry{}, Series{}, fmt.Errorf("series: %w", ErrNotFound)
	}
	for _, e := range b.entries(seriesID) {
		if e.Number == number {
			return *e, s, nil
		}
	}
	return Entry{}, s, fmt.Errorf("%s: %w", s.Format(number), ErrNotFound)
}

// Cancel voids an issued invoice. Nothing is deleted: the entry keeps its
// number, its content and now the reason, and drops out of the sales totals.
// A corrected invoice is issued on the next number.
func (b *Book) Cancel(seriesID string, number int64, reason string, today Date) (Entry, error) {
	s, ok := b.series(seriesID)
	if !ok {
		return Entry{}, fmt.Errorf("series: %w", ErrNotFound)
	}
	reason = clip(reason, maxText)
	for _, e := range b.entries(seriesID) {
		if e.Number != number {
			continue
		}
		if e.Status != Issued {
			return Entry{}, fmt.Errorf("%s is already %s", s.Format(number), e.Status)
		}
		if reason == "" {
			return Entry{}, errors.New("say why the invoice is cancelled")
		}
		e.Status, e.Reason, e.CancelledOn = Cancelled, reason, today
		return *e, nil
	}
	return Entry{}, fmt.Errorf("%s: %w", s.Format(number), ErrNotFound)
}
