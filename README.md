# EOPT-Compliant Sales Invoice Generator (PH)

Issue Philippine **Sales Invoices** checked against the fields the National Internal Revenue Code,
as amended by the Ease of Paying Taxes Act, and the BIR's invoicing regulations list — including,
from 16 October 2026, the creditable withholding line — with the VAT broken out the way the invoice has to show it, and
with the serial numbers of your authorised series handed out one at a time, in order, never twice.

One Go binary, no dependencies outside the standard library, no network access, one JSON file on
your own machine.

Explainer: <https://sreenivas-sadhu-prabhakara.github.io/eopt-compliant-sales-invoice-generator/>

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source
tools for micro and small businesses in India and the Philippines.

## What it does

Since RA 11976 the **invoice** — not the Official Receipt — is the principal document for a sale of
goods and for a sale of services alike. This tool does the three jobs an invoice pad and a
spreadsheet do badly.

**It will not let an invoice out with a mandated field missing.** Every draft is checked before a
number is spent: the date of the transaction, the quantity, the unit cost and the description of the
goods or nature of the service; your registered name, address and TIN with its branch code; and the
buyer's name, address and TIN once the sale is one that needs them; and, for an invoice dated from
16 October 2026, whether the buyer withholds tax. Each finding names the rule it
rests on. A finding marked *fix* blocks the invoice; warnings and notes do not.

**It gets the VAT breakdown right.** The sale is split into its VATable, zero-rated and VAT-exempt
parts, with the VAT as a separate item and the total due with the VAT inside it. VAT is worked
**once, on the sum of the taxable lines** — not line by line, which would let the printed VAT drift
a centavo per line from the rate times the printed VATable sales. Prices may be typed VAT-inclusive
or VAT-exclusive; either way the three sale figures plus the VAT add up to the total exactly.
When the buyer withholds creditable tax, the invoice shows **"Less: Creditable Withholding Tax"** at
the rate the buyer gives you, on the sale without VAT, and the **net amount payable** below it.

**It controls the series.** You register the run of numbers you are authorised to use. From then on
the tool issues the next number and only the next number: never outside the authorised range, never
twice, never skipping one, and no second series may overlap one already registered for the same
title and prefix. An issued invoice cannot be edited or deleted — only **cancelled** with a reason,
keeping its number and contents and leaving the sales totals, with the correction issued on the next
number. A page wasted before any sale was written on it is recorded as **spoiled** with a reason, so
the run of numbers has no unexplained hole. A number must be dated no earlier than the number before
it and no later than today.

Also: a register of every number used, by series and period, downloadable as CSV; a period summary
in the figures a sales book wants, naming the span of numbers used; and a self-audit of the whole
data file on every load, reporting any sequence, range, date-order or arithmetic fault, so a file
edited by hand does not pass unnoticed.

## Who it's for

Philippine MSMEs issuing invoices **without a registered accounting system** — sole proprietors,
small traders, service providers, freelancers, professionals, small shops and small contractors,
VAT-registered or not. Especially the ones working from a booklet printed under an Authority to
Print, where the arithmetic is done by hand and the only record of the series is the stub.

## The named rules it implements

| Rule | What the tool does with it |
|---|---|
| **RA 11976 (Ease of Paying Taxes Act)**, amending NIRC ss. 113 and 237 | The document is an *invoice*, for goods and for services alike. Six invoice titles are offered; no Official Receipt is issued as a principal document. |
| **RR 7-2024** | The implementing regulations for the invoicing provisions. Cited as the basis of the field checks. No transitional deadline is hard-coded — see *Scope and accuracy*. |
| **NIRC s. 113(B)(1)** | A VAT-registered seller's invoice carries the statement that the seller is VAT-registered, followed by the TIN. Printed on the sheet; a missing or branch-less TIN blocks the invoice. |
| **NIRC s. 113(B)(2)** | The total the purchaser pays, with the VAT shown as a separate item, and the VATable / zero-rated / VAT-exempt breakdown with the *VAT-EXEMPT SALE* and *ZERO-RATED SALE* labels where the sale calls for them. |
| **NIRC s. 113(B)(3)** | Date of the transaction, quantity, unit cost and description of the goods or nature of the service. Each one is a blocker if it is missing. |
| **NIRC s. 113(B)(4)** | For a sale of **₱1,000 or more to a VAT-registered purchaser**, the buyer's name, address and TIN become mandatory — and only then. Below the threshold, or to a non-VAT buyer, a walk-in sale needs none of them. Editable figure. |
| **NIRC s. 237**, as amended by RA 11976 | An invoice for each sale, mandatory from **₱500** for a non-VAT seller, with provision for that figure to be adjusted to its present value. Stated as a note on a smaller sale, not a blocker: the obligation turns on facts the tool cannot see. Editable figure. |
| **NIRC ss. 106 and 108** | VAT at **12%** on the gross selling price of goods and on gross sales of services — since RA 11976, counted when billed, not when collected. A parameter, not a constant. |
| **RR 6-2026** (published 1 October 2026, in force **16 October 2026**; [Grant Thornton, 21 October 2026](https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/bir-requires-creditable-withholding-tax-to-be-shown-separately-on-invoices/)) and **RMC 112-2026** ([SunStar, 3 November 2026](https://www.sunstar.com.ph/cebu/tell-it-to-sunstar-bir-clarifies-the-presentation-of-creditable-withholding-tax-cwt-in-sales-invoices-and-provides-transitory-compliance-guidelines); [Conventus Law, 11 November 2026](https://conventuslaw.com/report/philippines-bir-clarifies-rules-on-separate-presentation-of-cwt-in-invoices/)) | An invoice for a sale subject to creditable withholding tax shows that tax as a separate item, worded "Less: Withholding Tax", "Less: Creditable Withholding Tax" or "Less: CWT". For an invoice dated from 16 October 2026 the tool blocks until you say whether the buyer withholds; if yes, it prints "Less: Creditable Withholding Tax" and the net amount payable, and both go into the CSV. Earlier invoices are not asked. |
| **RR 18-2012** (Authority to Print) | A series may be declared as ATP-printed: the authority number and date, the serial range, and the printer's name, TIN, address and accreditation number are kept with the series and printed in the footnote. |
| Non-VAT legend, carried over from **RR 18-2012** | The legend *THIS DOCUMENT IS NOT VALID FOR CLAIM OF INPUT TAX* is printed while you are non-VAT. RR 7-2024 s. 8, as amended by RR 11-2024, requires it on supplementary documents such as official receipts ([NGCP customer bulletin 42, July 2024](https://ngcp.ph/Attachment-Uploads/2024-2024-07-25-08-58-59.07.05_Customer%20Bulletin%20No_42_EOPT-BIR-RRs0711-2024.pdf); [KPMG, June 2024](https://kpmg.com/ph/en/insights/2024/06/special-intax-june-2024-issue-1-volume-1.html)); the sources read do not say whether a non-VAT *invoice* must still carry it. A switch, defaulting to on: not a statement that the law requires it on an invoice. |
| Registered computerised system | The alternative series source: the acknowledgement certificate's control number and date. The tool warns that **it** is not the registered system — see below. |

Every rate and threshold above ships at its published value and is **editable in the interface**,
under the heading *check current rules*. Rates and thresholds are changed by law and this tool has
no way to know when that has happened; the arithmetic and the checks follow your figure.

## Install and run

Go 1.25 or later. Nothing outside the standard library.

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/eopt-compliant-sales-invoice-generator.git
cd eopt-compliant-sales-invoice-generator

# build it once, then run the binary anywhere
go build -o eopt-compliant-sales-invoice-generator .
./eopt-compliant-sales-invoice-generator

# or run it straight from the source directory
go run .

# choose a different port or data file
./eopt-compliant-sales-invoice-generator -addr 127.0.0.1:20201 -data ~/invoices.json

# the tests
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address, so it is not reachable from
your network unless you deliberately change `-addr`.

Fill in your business details under **Business & settings** first — registered name, TIN *with its
branch code*, registered address, and whether you are VAT-registered. Then register your series
under **Series**, copying the range and the authority number exactly as they are printed. After
that, an invoice is three fields and a line or two.

### What it stores

One JSON file at the path given by `-data`, printed when the tool starts and shown in the interface.
It holds your business details, your figures, your series and every number used from them. Writes go
to a temporary file in the same directory and are renamed into place, with owner-only permissions,
so an interrupted write cannot corrupt what you already had. Back it up by copying that one file.
Keep **one file per branch**: a branch has its own TIN branch code and its own series.

A file saved before 22 December 2026 opens unchanged and its invoices print as they were issued. One
dated from 16 October 2026 shows a note on screen, not on the print, that it does not say whether the
buyer withholds. The register CSV has two new last columns, `less_creditable_withholding_tax` and
`net_amount_payable`, empty where an invoice has no withholding line.

Money never touches a binary float. Amounts are integer **centavos**, quantities integer
thousandths, rates integer hundredths of a per cent, and all three cross the wire as decimal
*strings*, so nothing on the way can turn ₱0.10 into 0.09999999.

## Scope and accuracy — what it does NOT do

- **It is not registered with the BIR, and cannot be registered on your behalf.** A computerised
  system that issues principal invoices must be registered by the *taxpayer*, who holds the
  acknowledgement certificate for that system in that business. Unless you have done that for this
  software, what it prints is a **working copy for your records** and your ATP-printed booklet is the
  invoice you give the buyer. The tool prints that statement across the top of every sheet from an
  ATP series.
- **It files nothing and submits nothing.** No connection to the BIR or to any other system, no
  returns, no eFPS, no eBIRForms, no books of account. The period summary is for your own sales book.
- **It makes no outbound network call of any kind** — no account, no telemetry, no analytics, no
  update check, no third-party script or font.
- **No transitional deadline is hard-coded.** The dates for converting and consuming already-printed
  OR booklets under RR 7-2024 were extended at least once. Rather than ship a date that may have
  moved, the tool ships none and points you at your revenue district office.
- **It validates the shape of a TIN, not its existence.** Nine digits plus a three- or five-digit
  branch code. Whether a TIN was issued to the person named is something only the BIR can say.
- **It does not decide zero-rating or exemption.** It will mark a line and print the label; whether
  the sale qualifies rests on your own supporting documents, which no tool can read.
- **It prices no penalties.** Compromise penalties for a missing or defective invoice are assessed
  against the facts; the tool does not state an exposure it cannot know.
- **One withholding rate per invoice**, on the whole sale without VAT, typed from what the buyer
  tells you. The tool does not decide whether a buyer must withhold or at what rate; that turns on
  the buyer and the kind of payment. Bill parts withheld at different rates, or not at all, on
  separate invoices.
- **It issues no credit memos.** If a buyer turns out to withhold after the invoice went out, the
  seller corrects it with a credit memo, not by changing the invoice (RMC 112-2026, as summarised by
  [Conventus Law, 11 November 2026](https://conventuslaw.com/report/philippines-bir-clarifies-rules-on-separate-presentation-of-cwt-in-invoices/)).
- **It is not a bookkeeping system.** No inventory, no receivables, no payments, no collections, no
  withholding certificates, no payroll. It issues invoices and keeps the register of serial numbers.
- **No multi-user access and no audit of who typed what.** One person, one machine, one file.
- **This is not legal or tax advice.** Confirm the current rate, threshold, wording and deadline with
  the Bureau of Internal Revenue or your revenue district office before relying on anything here, and
  keep every copy of a cancelled invoice and every spoiled page with the booklet.

## Layout

```
main.go                   flags, the embedded interface, the listener
server.go                 the stdlib net/http JSON API
store.go                  one local JSON file, atomic write
internal/invoice/         every rule, pure: no clock, no files, no network
  money.go                centavos, thousandths, basis points; decimal strings on the wire
  ident.go                dates and TIN normalisation
  compute.go              line amounts and the VAT breakdown
  check.go                the mandated-field checks and the editable figures
  series.go               an authorised run of numbers and its counters
  book.go                 issue, spoil, cancel, and the series control
  report.go               register, period summary, self-audit, CSV
web/                      the local interface, embedded in the binary
docs/                     the GitHub Pages explainer
```

## Licence

MIT. See [LICENSE](LICENSE).
