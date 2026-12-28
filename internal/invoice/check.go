package invoice

import (
	"fmt"
	"strings"
)

// Level says what a finding does to an invoice.
type Level string

const (
	Block Level = "block" // the invoice cannot be issued until this is fixed
	Warn  Level = "warn"  // probably a mistake; the owner decides
	Info  Level = "info"  // something the rules say about this sale
)

// Finding is one thing the check has to say about a draft.
type Finding struct {
	Level   Level  `json:"level"`
	Field   string `json:"field"`
	Message string `json:"message"`
	Basis   string `json:"basis"` // the named rule, or that it is this tool's own control
}

// The rules a finding can rest on. Each is named as it is published; nothing
// here cites a section the tool does not implement.
const (
	BasisVATInvoice = "NIRC Sec. 113(B), as amended by RA 11976 · RR 7-2024"
	BasisInvoice    = "NIRC Sec. 237, as amended by RA 11976 · RR 7-2024"
	BasisControl    = "Series control of this tool"
	BasisCWTLine    = "RR 6-2026 · RMC 112-2026"
)

// The withholding line. From CWTLineFrom an invoice for a sale subject to
// creditable withholding tax shows that tax as a separate item: Revenue
// Regulations No. 6-2026, published 1 October 2026 and in force fifteen days
// later, and Revenue Memorandum Circular No. 112-2026, which accepts the
// wordings "Less: Withholding Tax", "Less: Creditable Withholding Tax" and
// "Less: CWT". Source: https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/bir-requires-creditable-withholding-tax-to-be-shown-separately-on-invoices/
const (
	CWTLineFrom  Date = "2026-10-16"
	CWTLineLabel      = "Less: Creditable Withholding Tax"
)

// Params are the figures the rules turn on. They ship at the published values
// and stay editable, because rates and thresholds are changed by law and the
// tool cannot know when that has happened.
type Params struct {
	VATRate              Percent `json:"vatRate"`
	BuyerDetailThreshold Money   `json:"buyerDetailThreshold"`
	InvoiceThreshold     Money   `json:"invoiceThreshold"`
	LowStock             int64   `json:"lowStock"`
	NonVATLegend         bool    `json:"nonVatLegend"`
}

// NonVATLegendText is printed on a non-VAT seller's invoice while
// Params.NonVATLegend is on.
const NonVATLegendText = "THIS DOCUMENT IS NOT VALID FOR CLAIM OF INPUT TAX"

// DefaultParams are the published figures as this tool was written.
func DefaultParams() Params {
	return Params{
		VATRate:              1200,   // 12% — NIRC Sec. 106 and 108
		BuyerDetailThreshold: 100000, // ₱1,000 — NIRC Sec. 113(B)(4)
		InvoiceThreshold:     50000,  // ₱500 — NIRC Sec. 237 as amended by RA 11976
		LowStock:             50,
		NonVATLegend:         true,
	}
}

// Validate refuses figures that could only be typing mistakes.
func (p Params) Validate() error {
	if p.VATRate <= 0 || p.VATRate > 5000 {
		return fmt.Errorf("a VAT rate of %s%% is outside 0–50%%: type the rate as a percentage, such as 12", p.VATRate)
	}
	if p.LowStock < 0 || p.LowStock > 100000 {
		return fmt.Errorf("the low-stock reminder must be between 0 and 100,000 numbers")
	}
	return nil
}

const (
	maxLines = 200
	maxText  = 200
)

// Prepared is a draft made ready: tidied, priced and checked.
type Prepared struct {
	Draft    Draft     `json:"draft"`
	Amounts  []Money   `json:"amounts"`
	Totals   Totals    `json:"totals"`
	Findings []Finding `json:"findings"`
}

// Blocked reports whether any finding stops the invoice being issued.
func Blocked(findings []Finding) bool {
	for _, f := range findings {
		if f.Level == Block {
			return true
		}
	}
	return false
}

// Prepare tidies a draft, prices it and checks it against the fields an
// invoice has to carry. It does not look at the series or the calendar; Book
// adds those checks, since only it knows what was issued before.
func Prepare(seller Seller, p Params, d Draft) Prepared {
	var fs []Finding
	add := func(level Level, field, basis, format string, args ...any) {
		fs = append(fs, Finding{Level: level, Field: field, Basis: basis, Message: fmt.Sprintf(format, args...)})
	}

	// ---- tidy ----
	d.Terms = clip(d.Terms, 60)
	d.Note = clip(d.Note, maxText)
	d.Buyer.Name = clip(d.Buyer.Name, maxText)
	d.Buyer.Address = clip(d.Buyer.Address, maxText)
	if tin, err := NormaliseTIN(d.Buyer.TIN); err != nil {
		d.Buyer.TIN = clip(d.Buyer.TIN, 30)
		add(Block, "buyer.tin", BasisControl, "Buyer's %v.", err)
	} else {
		d.Buyer.TIN = tin
	}
	if len(d.Lines) > maxLines {
		add(Block, "lines", BasisControl, "An invoice here holds at most %d lines; this one has %d.", maxLines, len(d.Lines))
		d.Lines = d.Lines[:maxLines]
	}
	lines := make([]Line, len(d.Lines))
	for i, l := range d.Lines {
		l.Description = clip(l.Description, maxText)
		l.Unit = clip(l.Unit, 20)
		switch {
		case !seller.VATRegistered:
			l.Category = "" // a non-VAT seller has no VAT categories to state
		case l.Category == "":
			l.Category = Vatable
		}
		lines[i] = l
	}
	d.Lines = lines
	if d.Withholding != WithholdingYes {
		d.CWTRate = 0 // a rate typed before the answer changed to no is not kept
	}

	// ---- the seller ----
	switch {
	case seller.RegisteredName == "":
		add(Block, "seller", BasisInvoice, "Your registered name is not set. Fill in the business details first.")
	case seller.TIN == "":
		add(Block, "seller", BasisInvoice, "Your TIN is not set. Fill in the business details first.")
	case !tinHasBranch(seller.TIN):
		add(Block, "seller", BasisInvoice, "Your TIN has no branch code. Add it under the business details.")
	case seller.Address == "":
		add(Block, "seller", BasisInvoice, "Your registered business address is not set.")
	}

	// ---- date, quantity, unit cost, description ----
	if !d.Date.Valid() {
		add(Block, "date", BasisInvoice, "The date of the transaction is missing or is not a real date.")
	}
	if len(d.Lines) == 0 {
		add(Block, "lines", BasisInvoice, "There is nothing on the invoice: add at least one line.")
	}
	for i, l := range d.Lines {
		n, field := i+1, fmt.Sprintf("lines.%d", i)
		if l.Description == "" {
			add(Block, field, BasisInvoice, "Line %d has no description of the goods or the nature of the service.", n)
		}
		if l.Qty <= 0 {
			add(Block, field, BasisInvoice, "Line %d has no quantity.", n)
		}
		if _, ok := lineAmount(l); !ok {
			add(Block, field, BasisControl, "Line %d does not add up: the discount is more than the line, or the amount is too large.", n)
		}
		if l.UnitPrice == 0 {
			add(Warn, field, BasisInvoice, "Line %d has a unit price of nought. If it is a free item, say so in the description.", n)
		}
		switch l.Category {
		case "", Vatable, ZeroRated, Exempt:
		default:
			add(Block, field, BasisVATInvoice, "Line %d has an unknown VAT category %q.", n, l.Category)
		}
	}

	// ---- tax withheld by the buyer ----
	switch d.Withholding {
	case WithholdingNo:
	case WithholdingYes:
		if d.CWTRate <= 0 || d.CWTRate > 5000 {
			add(Block, "withholding", BasisCWTLine, "Type the rate the buyer withholds at, more than 0%% and no more than 50%%, such as 2.")
		}
	case "":
		if d.Date.Valid() && d.Date >= CWTLineFrom {
			add(Block, "withholding", BasisCWTLine,
				"Say whether the buyer withholds tax from this payment. Since %s an invoice for a sale subject to creditable withholding shows that tax on its own line. For a walk-in buyer who has not said they withhold, choose No.",
				CWTLineFrom)
		}
	default:
		add(Block, "withholding", BasisControl, "%q is not an answer to whether the buyer withholds tax: use yes or no.", d.Withholding)
	}

	amounts, totals := Compute(d, seller.VATRegistered, p.VATRate)

	// ---- the buyer ----
	if seller.VATRegistered && d.Buyer.VATRegistered && totals.TotalDue >= p.BuyerDetailThreshold {
		var missing []string
		if d.Buyer.Name == "" {
			missing = append(missing, "registered name")
		}
		if d.Buyer.Address == "" {
			missing = append(missing, "address")
		}
		if d.Buyer.TIN == "" {
			missing = append(missing, "TIN")
		}
		if len(missing) > 0 {
			add(Block, "buyer", BasisVATInvoice,
				"A sale of ₱%s or more to a VAT-registered buyer must show the buyer's name, address and TIN. Missing: %s.",
				p.BuyerDetailThreshold, strings.Join(missing, ", "))
		}
	}

	// ---- what the rules say about this sale ----
	if len(d.Lines) > 0 && totals.TotalDue == 0 {
		add(Warn, "total", BasisControl, "The total comes to nought.")
	}
	if seller.VATRegistered {
		if totals.ExemptSales > 0 {
			add(Info, "total", BasisVATInvoice, "Part of this sale is exempt: the words VAT-EXEMPT SALE are printed on the invoice.")
		}
		if totals.ZeroRatedSales > 0 {
			add(Info, "total", BasisVATInvoice, "Part of this sale is zero-rated: the words ZERO-RATED SALE are printed on the invoice. Whether a sale qualifies for zero-rating rests on your own documents; this tool cannot tell.")
		}
	} else if len(d.Lines) > 0 && totals.TotalDue < p.InvoiceThreshold {
		add(Info, "total", BasisInvoice,
			"This sale is under ₱%s. A non-VAT seller must still issue an invoice if the buyer asks for one, or when the day's uninvoiced sales together reach that amount.",
			p.InvoiceThreshold)
	}

	return Prepared{Draft: d, Amounts: amounts, Totals: totals, Findings: fs}
}
