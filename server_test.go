package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/eopt-compliant-sales-invoice-generator/internal/invoice"
)

// The server's clock is fixed, so "today" in every test is 2 March 2026.
var testNow = time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui, func() time.Time { return testNow }), path
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if body != nil {
		raw, ok := body.(string)
		if !ok {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshalling the request: %v", err)
			}
			raw = string(encoded)
		}
		req = httptest.NewRequest(method, target, strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func want(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
}

const sellerJSON = `{"registeredName":"Tindahan ni Aling Rosa","tradeName":"","tin":"123456789-00000","address":"12 Mabini St, Quezon City","vatRegistered":true}`
const seriesJSON = `{"title":"Sales Invoice","source":"atp","prefix":"SI-","from":101,"to":103,"authorityNo":"OCN 1AU0000123456","authorityDate":"2026-01-05","printer":{"name":"Mabuhay Press","tin":"111222333000"}}`

func draftJSON(expect int, date, price string) string {
	return fmt.Sprintf(`{"seriesId":"s1","expect":%d,"draft":{"date":%q,"pricesIncludeVat":true,"buyer":{"name":"Lakbay Foods"},`+
		`"lines":[{"description":"Cooking oil 1L","unit":"btl","qty":"10","unitPrice":%q,"discount":"","category":"vatable"}]}}`, expect, date, price)
}

// setUp registers the seller and one three-number series.
func setUp(t *testing.T) (*Server, string) {
	t.Helper()
	srv, path := newTestServer(t)
	want(t, do(t, srv, http.MethodPut, "/api/seller", sellerJSON), http.StatusOK)
	want(t, do(t, srv, http.MethodPost, "/api/series", seriesJSON), http.StatusOK)
	return srv, path
}

func TestEmptyState(t *testing.T) {
	srv, path := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/api/state", nil)
	want(t, rec, http.StatusOK)
	state := decode[stateResponse](t, rec)
	if state.Today != "2026-03-02" || state.Params != invoice.DefaultParams() || len(state.Series) != 0 || len(state.Titles) == 0 {
		t.Errorf("state = %+v", state)
	}
	if !strings.Contains(rec.Body.String(), `"vatRate":"12"`) || !strings.Contains(rec.Body.String(), `"buyerDetailThreshold":"1000.00"`) {
		t.Errorf("rates and amounts must travel as decimal strings: %s", rec.Body.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("looking at an empty book must not create the data file")
	}
	if rec := do(t, srv, http.MethodGet, "/", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>") {
		t.Errorf("the interface is not served: %d", rec.Code)
	}
}

func TestIssueFlow(t *testing.T) {
	srv, path := setUp(t)

	rec := do(t, srv, http.MethodPost, "/api/preview", draftJSON(101, "2026-03-02", "112.00"))
	want(t, rec, http.StatusOK)
	preview := decode[invoice.Preview](t, rec)
	if preview.Blocked || preview.NumberText != "SI-101" || preview.Totals.VAT != 12000 || preview.Totals.TotalDue != 112000 {
		t.Fatalf("preview = %+v", preview)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the data file should exist after the seller was saved: %v", err)
	}
	before, _ := os.ReadFile(path)

	rec = do(t, srv, http.MethodPost, "/api/issue", draftJSON(101, "2026-03-02", "112.00"))
	want(t, rec, http.StatusOK)
	issued := decode[entryResponse](t, rec)
	if issued.NumberText != "SI-101" || issued.Entry.Status != invoice.Issued || issued.Series.AuthorityNo != "OCN 1AU0000123456" {
		t.Fatalf("issued = %+v", issued)
	}
	if after, _ := os.ReadFile(path); bytes.Equal(before, after) {
		t.Error("a preview must not write; an issue must")
	}

	// The same request again is a double click: the number has moved on.
	rec = do(t, srv, http.MethodPost, "/api/issue", draftJSON(101, "2026-03-02", "112.00"))
	want(t, rec, http.StatusConflict)

	// A draft with a field missing is refused with the findings that say why.
	rec = do(t, srv, http.MethodPost, "/api/issue", `{"seriesId":"s1","expect":102,"draft":{"date":"2026-03-02","lines":[]}}`)
	want(t, rec, http.StatusUnprocessableEntity)
	refused := decode[struct {
		Error    string            `json:"error"`
		Findings []invoice.Finding `json:"findings"`
	}](t, rec)
	if !strings.Contains(refused.Error, "at least one line") || len(refused.Findings) == 0 {
		t.Errorf("refused = %+v", refused)
	}

	// A future date is refused against the server's clock, not the client's.
	want(t, do(t, srv, http.MethodPost, "/api/issue", draftJSON(102, "2026-03-03", "112.00")), http.StatusUnprocessableEntity)

	// Spoil 102, issue 103, and the series is used up.
	want(t, do(t, srv, http.MethodPost, "/api/spoil", `{"seriesId":"s1","expect":102,"reason":"Torn"}`), http.StatusOK)
	want(t, do(t, srv, http.MethodPost, "/api/issue", draftJSON(103, "2026-03-02", "560.00")), http.StatusOK)
	want(t, do(t, srv, http.MethodPost, "/api/issue", draftJSON(104, "2026-03-02", "560.00")), http.StatusUnprocessableEntity)

	rec = do(t, srv, http.MethodPost, "/api/cancel", `{"seriesId":"s1","number":103,"reason":"Wrong amount"}`)
	want(t, rec, http.StatusOK)
	if got := decode[entryResponse](t, rec); got.Entry.Status != invoice.Cancelled || got.Entry.CancelledOn != "2026-03-02" {
		t.Errorf("cancelled = %+v", got.Entry)
	}
	want(t, do(t, srv, http.MethodPost, "/api/cancel", `{"seriesId":"s1","number":103,"reason":"again"}`), http.StatusBadRequest)
	want(t, do(t, srv, http.MethodPost, "/api/cancel", `{"seriesId":"s1","number":999,"reason":"x"}`), http.StatusNotFound)

	state := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if u := state.Series[0]; !u.Exhausted || u.Used != 3 || len(state.Audit) != 0 {
		t.Errorf("state = %+v", state)
	}

	rows := decode[struct{ Rows []invoice.Row }](t, do(t, srv, http.MethodGet, "/api/entries?series=s1", nil)).Rows
	if len(rows) != 3 || rows[1].Status != invoice.Spoiled || rows[2].Status != invoice.Cancelled {
		t.Errorf("rows = %+v", rows)
	}

	rec = do(t, srv, http.MethodGet, "/api/entry?series=s1&number=101", nil)
	want(t, rec, http.StatusOK)
	if got := decode[entryResponse](t, rec); got.Entry.Seller.TIN != "123-456-789-00000" || got.Entry.Lines[0].Unit != "btl" {
		t.Errorf("entry = %+v", got.Entry)
	}
	want(t, do(t, srv, http.MethodGet, "/api/entry?series=s1&number=x", nil), http.StatusBadRequest)
	want(t, do(t, srv, http.MethodGet, "/api/entry?series=s1&number=102000", nil), http.StatusNotFound)

	summary := decode[invoice.Summary](t, do(t, srv, http.MethodGet, "/api/summary?from=2026-03-01&to=2026-03-31", nil))
	if summary.Issued != 1 || summary.Cancelled != 1 || summary.Spoiled != 1 || summary.VAT != 12000 || summary.TotalDue != 112000 {
		t.Errorf("summary = %+v", summary)
	}
	want(t, do(t, srv, http.MethodGet, "/api/summary?from=2026-03-31&to=2026-03-01", nil), http.StatusBadRequest)
	want(t, do(t, srv, http.MethodGet, "/api/summary?from=March", nil), http.StatusBadRequest)

	rec = do(t, srv, http.MethodGet, "/api/register.csv", nil)
	want(t, rec, http.StatusOK)
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || strings.Count(rec.Body.String(), "\n") != 4 {
		t.Errorf("csv = %q %s", rec.Header().Get("Content-Type"), rec.Body.String())
	}

	// Everything survives a restart, and the file is the owner's alone.
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(b *invoice.Book) {
		if len(b.Entries) != 3 || len(b.Audit()) != 0 || b.Seller.RegisteredName != "Tindahan ni Aling Rosa" {
			t.Errorf("reopened book = %+v", b)
		}
	})
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSettingsAndSeries(t *testing.T) {
	srv, _ := setUp(t)
	want(t, do(t, srv, http.MethodPut, "/api/seller", `{"registeredName":"x","tin":"123","address":"a"}`), http.StatusBadRequest)
	want(t, do(t, srv, http.MethodPost, "/api/series", seriesJSON), http.StatusBadRequest) // overlaps itself
	want(t, do(t, srv, http.MethodPut, "/api/params", `{"vatRate":"0","buyerDetailThreshold":"1000","invoiceThreshold":"500","lowStock":50,"nonVatLegend":true}`), http.StatusBadRequest)
	want(t, do(t, srv, http.MethodPut, "/api/params", `{"vatRate":"twelve"}`), http.StatusBadRequest)
	want(t, do(t, srv, http.MethodPut, "/api/params", `{"vatRate":"12","surprise":1}`), http.StatusBadRequest)

	rec := do(t, srv, http.MethodPut, "/api/params", `{"vatRate":"12.5","buyerDetailThreshold":"2,000","invoiceThreshold":"500","lowStock":1,"nonVatLegend":false}`)
	want(t, rec, http.StatusOK)
	state := decode[stateResponse](t, rec)
	if state.Params.VATRate != 1250 || state.Params.BuyerDetailThreshold != 200000 || state.Params.NonVATLegend {
		t.Errorf("params = %+v", state.Params)
	}
	if preview := decode[invoice.Preview](t, do(t, srv, http.MethodPost, "/api/preview", draftJSON(101, "2026-03-02", "112.50"))); preview.Totals.VAT != 12500 {
		t.Errorf("the edited rate must be the one used: %+v", preview.Totals)
	}

	want(t, do(t, srv, http.MethodDelete, "/api/series?id=nope", nil), http.StatusNotFound)
	rec = do(t, srv, http.MethodDelete, "/api/series?id=s1", nil)
	want(t, rec, http.StatusOK)
	if state := decode[stateResponse](t, rec); len(state.Series) != 0 {
		t.Errorf("series = %+v", state.Series)
	}
	want(t, do(t, srv, http.MethodPost, "/api/preview", draftJSON(101, "2026-03-02", "1.00")), http.StatusNotFound)
}

// A page on another origin must not be able to write to the book.
func TestCrossSiteWritesRefused(t *testing.T) {
	srv, _ := setUp(t)

	plain := httptest.NewRequest(http.MethodPost, "/api/issue", strings.NewReader(draftJSON(101, "2026-03-02", "1.00")))
	plain.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, plain)
	want(t, rec, http.StatusUnsupportedMediaType)

	foreign := httptest.NewRequest(http.MethodPost, "/api/issue", strings.NewReader(draftJSON(101, "2026-03-02", "1.00")))
	foreign.Header.Set("Content-Type", "application/json")
	foreign.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, foreign)
	want(t, rec, http.StatusForbidden)

	own := httptest.NewRequest(http.MethodPost, "/api/issue", strings.NewReader(draftJSON(101, "2026-03-02", "1.00")))
	own.Header.Set("Content-Type", "application/json")
	own.Header.Set("Origin", "http://"+own.Host)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, own)
	want(t, rec, http.StatusOK)

	state := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if state.Series[0].Used != 1 {
		t.Errorf("only the tool's own page may issue: %d numbers used", state.Series[0].Used)
	}
}

func TestStoreBadFileAndFailedSave(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(bad); err == nil {
		t.Error("a damaged data file must be refused, not silently replaced")
	}
	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(empty); err != nil {
		t.Errorf("an empty file is an empty book: %v", err)
	}

	// A save that cannot land must leave memory as it was: no number is ever
	// shown as used when it is not on disk.
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(filepath.Join(locked, "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) // so the test directory can be removed
	err = store.Write(func(b *invoice.Book) error {
		return b.SetSeller(invoice.Seller{RegisteredName: "n", TIN: "123456789000", Address: "a"})
	})
	if err == nil {
		t.Fatal("the save should have failed")
	}
	store.Read(func(b *invoice.Book) {
		if b.Seller.RegisteredName != "" {
			t.Error("a change that was not saved must be undone in memory")
		}
	})
	if leftovers, _ := filepath.Glob(filepath.Join(locked, "*.tmp-*")); len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}
}
