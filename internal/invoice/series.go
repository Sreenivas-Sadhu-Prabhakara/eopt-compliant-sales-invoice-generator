package invoice

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Source says where a series of serial numbers gets its authority.
type Source string

const (
	// SourceATP is a booklet or pad printed by a BIR-accredited printer under
	// an Authority to Print. The printed page is the invoice; this tool keeps
	// the register beside it.
	SourceATP Source = "atp"
	// SourceCAS is a computerised system the taxpayer has registered with the
	// BIR themselves and holds an Acknowledgement Certificate for.
	SourceCAS Source = "cas"
)

// Titles are the names an invoice goes by. After RA 11976 they are all
// invoices: the old Official Receipt is no longer the principal document for
// services.
func Titles() []string {
	return []string{"Sales Invoice", "Service Invoice", "Cash Invoice", "Charge Invoice", "Credit Invoice", "Billing Invoice"}
}

// Printer is the accredited printer named at the foot of an ATP-printed page.
type Printer struct {
	Name              string `json:"name"`
	TIN               string `json:"tin"`
	Address           string `json:"address"`
	AccreditationNo   string `json:"accreditationNo"`
	AccreditationDate Date   `json:"accreditationDate"`
}

// Series is one authorised run of serial numbers, From to To inclusive.
type Series struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Source        Source  `json:"source"`
	Prefix        string  `json:"prefix"`
	From          int64   `json:"from"`
	To            int64   `json:"to"`
	Width         int     `json:"width"` // digits the number is zero-padded to
	AuthorityNo   string  `json:"authorityNo"`
	AuthorityDate Date    `json:"authorityDate"`
	Printer       Printer `json:"printer"`
	AddedOn       Date    `json:"addedOn"`
}

const maxSerial = 999_999_999_999

// Format writes serial n the way it is printed: prefix, then zero-padded.
func (s Series) Format(n int64) string {
	return fmt.Sprintf("%s%0*d", s.Prefix, s.Width, n)
}

// Size is how many numbers the series holds.
func (s Series) Size() int64 { return s.To - s.From + 1 }

// overlaps reports whether two series could ever print the same number on the
// same kind of document.
func (s Series) overlaps(o Series) bool {
	return s.Title == o.Title && s.Prefix == o.Prefix && s.From <= o.To && o.From <= s.To
}

// tidy trims a series as typed and checks it can stand as an authorised run.
func (s Series) tidy(today Date) (Series, error) {
	s.Title = clip(s.Title, 40)
	s.Prefix = strings.ToUpper(clip(s.Prefix, 10))
	s.AuthorityNo = clip(s.AuthorityNo, 60)
	s.Printer.Name = clip(s.Printer.Name, maxText)
	s.Printer.Address = clip(s.Printer.Address, maxText)
	s.Printer.AccreditationNo = clip(s.Printer.AccreditationNo, 60)

	if !slices.Contains(Titles(), s.Title) {
		return s, fmt.Errorf("%q is not one of the invoice titles: %s", s.Title, strings.Join(Titles(), ", "))
	}
	if s.Source != SourceATP && s.Source != SourceCAS {
		return s, fmt.Errorf("say whether the series comes from an Authority to Print or from a system you have registered")
	}
	for _, r := range s.Prefix {
		if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' && r != '/' {
			return s, fmt.Errorf("the prefix %q may hold only letters, digits, - and /", s.Prefix)
		}
	}
	if s.From < 1 || s.To > maxSerial {
		return s, fmt.Errorf("serial numbers run from 1 to %d", int64(maxSerial))
	}
	if s.To < s.From {
		return s, fmt.Errorf("the series ends at %d, before it starts at %d", s.To, s.From)
	}
	if natural := len(strconv.FormatInt(s.To, 10)); s.Width < natural {
		s.Width = natural
	}
	if s.Width > 14 {
		return s, fmt.Errorf("a serial number is padded to at most 14 digits")
	}
	if s.AuthorityNo == "" {
		if s.Source == SourceATP {
			return s, fmt.Errorf("type the Authority to Print number printed at the foot of the booklet")
		}
		return s, fmt.Errorf("type the control number of your Acknowledgement Certificate")
	}
	if !s.AuthorityDate.Valid() {
		return s, fmt.Errorf("the date of the authority is missing or is not a real date")
	}
	if today < s.AuthorityDate {
		return s, fmt.Errorf("the authority is dated %s, which is still in the future", s.AuthorityDate)
	}
	if s.Source == SourceCAS {
		s.Printer = Printer{} // a registered system has no printer
		return s, nil
	}
	tin, err := NormaliseTIN(s.Printer.TIN)
	if err != nil {
		return s, fmt.Errorf("printer's %w", err)
	}
	s.Printer.TIN = tin
	if s.Printer.AccreditationDate != "" && !s.Printer.AccreditationDate.Valid() {
		return s, fmt.Errorf("the printer's accreditation date is not a real date")
	}
	return s, nil
}

// Usage is a series with its counters worked out.
type Usage struct {
	Series
	Used      int64  `json:"used"`
	Remaining int64  `json:"remaining"`
	Next      int64  `json:"next"` // 0 once the series is used up
	NextText  string `json:"nextText"`
	FirstText string `json:"firstText"`
	LastText  string `json:"lastText"`
	Exhausted bool   `json:"exhausted"`
	Low       bool   `json:"low"` // at or under the reminder level, time to order the next series
}
