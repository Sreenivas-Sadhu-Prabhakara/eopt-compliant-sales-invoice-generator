package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/eopt-compliant-sales-invoice-generator/internal/invoice"
)

// maxBodyBytes caps every request body. An invoice of two hundred lines is a
// small fraction of this.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time // injected so a test can fix the day
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A page open in another tab must not be able to issue an invoice here. A
	// browser names the page a write comes from; anything but this tool's own
	// address is refused.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("this request did not come from the tool's own page"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/entries", s.handleEntries)
	s.mux.HandleFunc("GET /api/entry", s.handleEntry)
	s.mux.HandleFunc("GET /api/summary", s.handleSummary)
	s.mux.HandleFunc("GET /api/register.csv", s.handleCSV)

	s.mux.HandleFunc("PUT /api/seller", s.handlePutSeller)
	s.mux.HandleFunc("PUT /api/params", s.handlePutParams)
	s.mux.HandleFunc("POST /api/series", s.handleAddSeries)
	s.mux.HandleFunc("DELETE /api/series", s.handleRemoveSeries)
	s.mux.HandleFunc("POST /api/preview", s.handlePreview)
	s.mux.HandleFunc("POST /api/issue", s.handleIssue)
	s.mux.HandleFunc("POST /api/spoil", s.handleSpoil)
	s.mux.HandleFunc("POST /api/cancel", s.handleCancel)
}

func (s *Server) today() invoice.Date { return invoice.DateOf(s.now()) }

// ---------- reads ----------

type stateResponse struct {
	Today        invoice.Date    `json:"today"`
	DataFile     string          `json:"dataFile"`
	Seller       invoice.Seller  `json:"seller"`
	Params       invoice.Params  `json:"params"`
	Defaults     invoice.Params  `json:"defaults"`
	Titles       []string        `json:"titles"`
	Series       []invoice.Usage `json:"series"`
	Audit        []string        `json:"audit"`
	NonVATLegend string          `json:"nonVatLegendText"`
	CWTLine      cwtLine         `json:"cwtLine"`
}

// cwtLine is the rule on the withholding line of an invoice, for the interface.
type cwtLine struct {
	From  invoice.Date `json:"from"`
	Label string       `json:"label"`
}

func (s *Server) state() stateResponse {
	out := stateResponse{
		Today:        s.today(),
		DataFile:     s.store.Path(),
		Defaults:     invoice.DefaultParams(),
		Titles:       invoice.Titles(),
		NonVATLegend: invoice.NonVATLegendText,
		CWTLine:      cwtLine{From: invoice.CWTLineFrom, Label: invoice.CWTLineLabel},
	}
	s.store.Read(func(b *invoice.Book) {
		out.Seller = b.Seller
		out.Params = b.Params
		out.Series = b.Usages()
		out.Audit = b.Audit()
	})
	return out
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.state())
}

// period reads the optional from and to dates of a report.
func period(r *http.Request) (from, to invoice.Date, err error) {
	from = invoice.Date(strings.TrimSpace(r.URL.Query().Get("from")))
	to = invoice.Date(strings.TrimSpace(r.URL.Query().Get("to")))
	for _, d := range []invoice.Date{from, to} {
		if d != "" && !d.Valid() {
			return "", "", fmt.Errorf("%q is not a date: use YYYY-MM-DD", d)
		}
	}
	if from != "" && to != "" && to < from {
		return "", "", fmt.Errorf("the period ends on %s, before it starts on %s", to, from)
	}
	return from, to, nil
}

func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	from, to, err := period(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var rows []invoice.Row
	s.store.Read(func(b *invoice.Book) { rows = b.Rows(r.URL.Query().Get("series"), from, to) })
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

// entryResponse is one serial number with everything needed to print it.
type entryResponse struct {
	Entry      invoice.Entry  `json:"entry"`
	Series     invoice.Series `json:"series"`
	NumberText string         `json:"numberText"`
}

func entryOf(e invoice.Entry, series invoice.Series) entryResponse {
	return entryResponse{Entry: e, Series: series, NumberText: series.Format(e.Number)}
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.ParseInt(r.URL.Query().Get("number"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("number must be a whole number"))
		return
	}
	var out entryResponse
	s.store.Read(func(b *invoice.Book) {
		var e invoice.Entry
		var series invoice.Series
		if e, series, err = b.Find(r.URL.Query().Get("series"), number); err == nil {
			out = entryOf(e, series)
		}
	})
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	from, to, err := period(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out invoice.Summary
	s.store.Read(func(b *invoice.Book) { out = b.Summary(from, to) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	from, to, err := period(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="invoice-register.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the owner simply downloads it again.
	s.store.Read(func(b *invoice.Book) { _ = b.WriteCSV(w, from, to) })
}

// ---------- writes ----------

func (s *Server) handlePutSeller(w http.ResponseWriter, r *http.Request) {
	var in invoice.Seller
	if !s.decode(w, r, &in) {
		return
	}
	s.write(w, func(b *invoice.Book) error { return b.SetSeller(in) }, func() any { return s.state() })
}

func (s *Server) handlePutParams(w http.ResponseWriter, r *http.Request) {
	var in invoice.Params
	if !s.decode(w, r, &in) {
		return
	}
	s.write(w, func(b *invoice.Book) error { return b.SetParams(in) }, func() any { return s.state() })
}

func (s *Server) handleAddSeries(w http.ResponseWriter, r *http.Request) {
	var in invoice.Series
	if !s.decode(w, r, &in) {
		return
	}
	s.write(w, func(b *invoice.Book) error {
		_, err := b.AddSeries(in, s.today())
		return err
	}, func() any { return s.state() })
}

func (s *Server) handleRemoveSeries(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	s.write(w, func(b *invoice.Book) error { return b.RemoveSeries(id) }, func() any { return s.state() })
}

type draftRequest struct {
	SeriesID string        `json:"seriesId"`
	Expect   int64         `json:"expect"` // the number the page showed as next
	Draft    invoice.Draft `json:"draft"`
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var in draftRequest
	if !s.decode(w, r, &in) {
		return
	}
	var out invoice.Preview
	var err error
	s.store.Read(func(b *invoice.Book) { out, err = b.Preview(in.SeriesID, in.Draft, s.today()) })
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	var in draftRequest
	if !s.decode(w, r, &in) {
		return
	}
	var out entryResponse
	s.write(w, func(b *invoice.Book) error {
		e, err := b.Issue(in.SeriesID, in.Expect, in.Draft, s.now())
		if err != nil {
			return err
		}
		_, series, err := b.Find(e.SeriesID, e.Number)
		out = entryOf(e, series)
		return err
	}, func() any { return out })
}

type spoilRequest struct {
	SeriesID string       `json:"seriesId"`
	Expect   int64        `json:"expect"`
	Date     invoice.Date `json:"date"`
	Reason   string       `json:"reason"`
}

func (s *Server) handleSpoil(w http.ResponseWriter, r *http.Request) {
	var in spoilRequest
	if !s.decode(w, r, &in) {
		return
	}
	if in.Date == "" {
		in.Date = s.today()
	}
	s.write(w, func(b *invoice.Book) error {
		_, err := b.Spoil(in.SeriesID, in.Expect, in.Date, in.Reason, s.now())
		return err
	}, func() any { return s.state() })
}

type cancelRequest struct {
	SeriesID string `json:"seriesId"`
	Number   int64  `json:"number"`
	Reason   string `json:"reason"`
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var in cancelRequest
	if !s.decode(w, r, &in) {
		return
	}
	var out entryResponse
	s.write(w, func(b *invoice.Book) error {
		e, err := b.Cancel(in.SeriesID, in.Number, in.Reason, s.today())
		if err != nil {
			return err
		}
		_, series, err := b.Find(e.SeriesID, e.Number)
		out = entryOf(e, series)
		return err
	}, func() any { return out })
}

// ---------- plumbing ----------

// write runs one change through the store and answers with either the failure
// or the result, never both.
func (s *Server) write(w http.ResponseWriter, change func(b *invoice.Book) error, result func() any) {
	if err := s.store.Write(change); err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result())
}

// decode reads a JSON body. Insisting on the JSON content type is what makes a
// browser ask permission before another site's page can send a write here, and
// this server never grants it.
func (s *Server) decode(w http.ResponseWriter, r *http.Request, target any) bool {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("send the request as application/json"))
		return false
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the request: %w", err))
		return false
	}
	return true
}

// writeFailure picks the status a domain error deserves.
func writeFailure(w http.ResponseWriter, err error) {
	var blocked *invoice.BlockedError
	switch {
	case errors.As(err, &blocked):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "findings": blocked.Findings})
	case errors.Is(err, invoice.ErrConflict):
		writeError(w, http.StatusConflict, errors.New("another invoice took that number a moment ago; nothing was recorded — check the next number and issue again"))
	case errors.Is(err, invoice.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	default:
		writeError(w, http.StatusBadRequest, err)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload) // the status is already sent; a broken connection has nobody left to tell
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
