package invoice

// Category is how one line of the invoice stands for VAT.
type Category string

const (
	Vatable   Category = "vatable" // subject to VAT at the going rate
	ZeroRated Category = "zero"    // subject to VAT at zero per cent
	Exempt    Category = "exempt"  // outside VAT altogether
)

// Seller is the business issuing the invoice, as registered with the BIR.
type Seller struct {
	RegisteredName string `json:"registeredName"`
	TradeName      string `json:"tradeName"`
	TIN            string `json:"tin"` // with branch code
	Address        string `json:"address"`
	VATRegistered  bool   `json:"vatRegistered"`
}

// Buyer is the purchaser. Most fields are optional for a walk-in sale and
// become mandatory once the sale is to a VAT-registered buyer at or above the
// threshold in Params.
type Buyer struct {
	Name          string `json:"name"`
	TIN           string `json:"tin"`
	Address       string `json:"address"`
	VATRegistered bool   `json:"vatRegistered"`
}

// Line is one item sold or one service rendered.
type Line struct {
	Description string   `json:"description"`
	Unit        string   `json:"unit"`
	Qty         Qty      `json:"qty"`
	UnitPrice   Money    `json:"unitPrice"`
	Discount    Money    `json:"discount"` // off this line, in the same price basis
	Category    Category `json:"category"` // ignored for a non-VAT seller
}

// Draft is an invoice as typed, before it has a serial number.
type Draft struct {
	Date             Date   `json:"date"` // date of the transaction
	Buyer            Buyer  `json:"buyer"`
	Terms            string `json:"terms"`
	PricesIncludeVAT bool   `json:"pricesIncludeVat"`
	Lines            []Line `json:"lines"`
	Note             string `json:"note"`
	// Withholding says whether the buyer withholds creditable tax from this
	// payment; CWTRate is the rate they withhold at, on the sale without VAT.
	// Both are empty on every invoice issued before the tool asked.
	Withholding Withholding `json:"withholding,omitempty"`
	CWTRate     Percent     `json:"cwtRate,omitempty"`
}

// Withholding is the answer to one question on an invoice: does the buyer
// withhold creditable tax from what they pay for this sale?
type Withholding string

const (
	WithholdingYes Withholding = "yes"
	WithholdingNo  Withholding = "no"
)

// Totals is the breakdown a VAT invoice has to show: the sale split into its
// taxable, zero-rated and exempt parts, the VAT as its own figure, and the
// total the buyer pays with the VAT inside it. For a non-VAT seller only
// TotalDue is filled.
type Totals struct {
	VatableSales   Money   `json:"vatableSales"` // net of VAT
	VAT            Money   `json:"vat"`
	ZeroRatedSales Money   `json:"zeroRatedSales"`
	ExemptSales    Money   `json:"exemptSales"`
	TotalDue       Money   `json:"totalDue"`
	VATRate        Percent `json:"vatRate"` // the rate these figures were worked at
	// CWT is the withholding line and NetPayable what the buyer then hands
	// over; both only when the buyer withholds. TotalDue does not change.
	CWT        Money `json:"cwt,omitempty"`
	NetPayable Money `json:"netPayable,omitempty"`
}

// maxMoney is the largest amount any one line may come to: what ParseMoney
// itself can read.
const maxMoney Money = 999_999_999_999

// lineAmount is quantity × unit price, less the line discount, in the basis
// the prices were typed in. ok is false when the line is out of range or the
// discount is more than the line.
func lineAmount(l Line) (amount Money, ok bool) {
	gross := Money(mulDivRound(int64(l.Qty), int64(l.UnitPrice), 1000))
	if l.Qty < 0 || l.UnitPrice < 0 || l.Discount < 0 || gross > maxMoney || l.Discount > gross {
		return 0, false
	}
	return gross - l.Discount, true
}

// Compute prices every line and works out the totals.
//
// VAT is worked once, on the sum of the taxable lines, not line by line:
// rounding each line separately would let the printed VAT drift from the rate
// times the printed taxable sales by a centavo per line.
//
// With VAT-inclusive prices the VAT is taken out of the taxable sum:
// VAT = sum × rate ÷ (100% + rate). With VAT-exclusive prices it is added on
// top: VAT = sum × rate ÷ 100%. Either way the three sale figures plus the VAT
// add up to the total due, exactly.
func Compute(d Draft, vatRegistered bool, rate Percent) ([]Money, Totals) {
	amounts := make([]Money, len(d.Lines))
	var t Totals
	var taxable Money
	for i, l := range d.Lines {
		amount, _ := lineAmount(l)
		amounts[i] = amount
		switch {
		case !vatRegistered:
			t.TotalDue += amount
		case l.Category == ZeroRated:
			t.ZeroRatedSales += amount
		case l.Category == Exempt:
			t.ExemptSales += amount
		default:
			taxable += amount
		}
	}
	if !vatRegistered {
		withhold(&t, d)
		return amounts, t
	}
	t.VATRate = rate
	if d.PricesIncludeVAT {
		t.VAT = Money(mulDivRound(int64(taxable), int64(rate), 10000+int64(rate)))
		t.VatableSales = taxable - t.VAT
	} else {
		t.VAT = Money(mulDivRound(int64(taxable), int64(rate), 10000))
		t.VatableSales = taxable
	}
	t.TotalDue = t.VatableSales + t.VAT + t.ZeroRatedSales + t.ExemptSales
	withhold(&t, d)
	return amounts, t
}

// withhold works the withholding line: one rate on the whole sale net of VAT,
// rounded once, half up.
//
// shortcut: one rate per invoice; add a rate per line if users need to bill
// parts withheld at different rates on one invoice.
func withhold(t *Totals, d Draft) {
	if d.Withholding != WithholdingYes {
		return
	}
	t.CWT = Money(mulDivRound(int64(t.TotalDue-t.VAT), int64(d.CWTRate), 10000))
	t.NetPayable = t.TotalDue - t.CWT
}
