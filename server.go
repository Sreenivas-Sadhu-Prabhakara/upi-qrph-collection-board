package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/upi-qrph-collection-board/internal/collect"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind — no payment service provider, no webhook, no
// bank. That is why nothing this API returns ever says a payment was confirmed.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	// now is the clock, swapped in tests so a recorded time is predictable.
	now func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another tab
	// reading somebody's customer list.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/dues", s.handleDues)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/spread", s.handleSpread)
	s.mux.HandleFunc("GET /api/code", s.handleCode)
	s.mux.HandleFunc("GET /api/qr.svg", s.handleQRImage)
	s.mux.HandleFunc("GET /api/ledger", s.handleLedger)

	s.mux.HandleFunc("GET /api/collection-ledger.csv", s.handleLedgerCSV)
	s.mux.HandleFunc("GET /api/collection-board.csv", s.handleBoardCSV)
	s.mux.HandleFunc("GET /api/collection-spread.csv", s.handleSpreadCSV)
	s.mux.HandleFunc("GET /api/pending-dues.csv", s.handleDuesCSV)

	s.mux.HandleFunc("POST /api/invoice", s.handleInvoice)
	s.mux.HandleFunc("POST /api/collection", s.handleCollection)
	s.mux.HandleFunc("POST /api/reversal", s.handleReversal)
	s.mux.HandleFunc("POST /api/reconciliation", s.handleReconciliation)
	s.mux.HandleFunc("POST /api/void", s.handleVoid)

	s.mux.HandleFunc("PUT /api/actor", s.handlePutActor)
	s.mux.HandleFunc("PUT /api/firm", s.handlePutFirm)
	s.mux.HandleFunc("PUT /api/payee", s.handlePutPayee)
	s.mux.HandleFunc("PUT /api/proof", s.handlePutProof)
}

// ---------- reads ----------

type methodInfo struct {
	Code           collect.Method `json:"code"`
	Label          string         `json:"label"`
	Bucket         collect.Bucket `json:"bucket"`
	NeedsReference bool           `json:"needsReference"`
}

type stateResponse struct {
	Today    collect.Date        `json:"today"`
	DataFile string              `json:"dataFile"`
	Firm     collect.Firm        `json:"firm"`
	Actors   []collect.Actor     `json:"actors"`
	Methods  []methodInfo        `json:"methods"`
	Rails    []collect.Rail      `json:"rails"`
	Days     []collect.Date      `json:"days"`
	Entries  int                 `json:"entries"`
	Summary  collect.DuesSummary `json:"summary"`
	// Caveat is the sentence the interface prints at the top of every screen.
	// It is produced here rather than written into the page, so the one place
	// it is worded is the same place the API is defined.
	Caveat string `json:"caveat"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := collect.DateOf(s.now())
	out := stateResponse{
		Today:    today,
		DataFile: s.store.Path(),
		Actors:   []collect.Actor{},
		Methods:  []methodInfo{},
		Days:     []collect.Date{},
		Caveat: "This tool records who said money was collected. It cannot see whether money arrived: " +
			"it makes no network call of any kind, to a bank, a payment service provider or anybody else. " +
			"Every figure here is an attestation with a name and a time against it, never a confirmed receipt.",
	}
	for _, method := range collect.AllMethods() {
		out.Methods = append(out.Methods, methodInfo{
			Code: method, Label: method.Label(), Bucket: method.Bucket(), NeedsReference: method.NeedsReference(),
		})
	}
	s.store.Read(func(l *collect.Ledger) {
		out.Firm = l.Firm
		out.Actors = append(out.Actors, l.Actors...)
		out.Entries = len(l.Entries)
		out.Days = append(out.Days, l.DaysWithCollections()...)
		out.Summary = l.SummariseDues(today)
		out.Rails = collect.RailsFor(l.Firm.Currency)
	})
	writeJSON(w, http.StatusOK, out)
}

type duesResponse struct {
	AsOf     collect.Date           `json:"asOf"`
	Invoices []collect.InvoiceState `json:"invoices"`
	Pending  []collect.InvoiceState `json:"pending"`
	Summary  collect.DuesSummary    `json:"summary"`
}

func (s *Server) handleDues(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf", collect.DateOf(s.now()))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := duesResponse{AsOf: asOf, Invoices: []collect.InvoiceState{}, Pending: []collect.InvoiceState{}}
	s.store.Read(func(l *collect.Ledger) {
		out.Invoices = append(out.Invoices, l.Invoices(asOf)...)
		out.Pending = append(out.Pending, l.PendingDues(asOf)...)
		out.Summary = l.SummariseDues(asOf)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	board, err := s.board(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, board)
}

func (s *Server) board(r *http.Request) (collect.Board, error) {
	day, err := dateParam(r, "on", collect.DateOf(s.now()))
	if err != nil {
		return collect.Board{}, err
	}
	var out collect.Board
	s.store.Read(func(l *collect.Ledger) { out = l.BoardOn(day) })
	return out, nil
}

func (s *Server) handleSpread(w http.ResponseWriter, r *http.Request) {
	spread, _, err := s.spread(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, spread)
}

func (s *Server) spread(r *http.Request) (collect.Spread, collect.Currency, error) {
	today := collect.DateOf(s.now())
	to, err := dateParam(r, "to", today)
	if err != nil {
		return collect.Spread{}, "", err
	}
	from, err := dateParam(r, "from", to.AddDays(-13))
	if err != nil {
		return collect.Spread{}, "", err
	}
	if from.DaysUntil(to) > 366 {
		return collect.Spread{}, "", fmt.Errorf("%s to %s is more than a year; ask for a shorter window", from, to)
	}
	var out collect.Spread
	var currency collect.Currency
	s.store.Read(func(l *collect.Ledger) {
		out = l.SpreadOver(from, to)
		currency = l.Firm.Currency
	})
	return out, currency, nil
}

// handleCode draws a payment code for one invoice.
//
// The request carries an invoice reference and a rail. IT CARRIES NO PAYEE, and
// there is no parameter here that could. Everything a customer's application
// would pay to is read from the firm's stored settings inside collect.CodeFor.
func (s *Server) handleCode(w http.ResponseWriter, r *http.Request) {
	code, err := s.code(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, code)
}

func (s *Server) code(r *http.Request) (collect.PaymentCode, error) {
	query := r.URL.Query()
	reference := strings.TrimSpace(query.Get("invoice"))
	if reference == "" {
		return collect.PaymentCode{}, fmt.Errorf("which invoice is the code for?")
	}
	rail, err := collect.ParseRail(query.Get("rail"))
	if err != nil {
		return collect.PaymentCode{}, err
	}

	var code collect.PaymentCode
	var buildErr error
	s.store.Read(func(l *collect.Ledger) {
		found := false
		for _, state := range l.Invoices(collect.DateOf(s.now())) {
			if strings.EqualFold(state.Invoice, reference) {
				code, buildErr = collect.CodeFor(l.Firm, state, rail)
				found = true
				break
			}
		}
		if !found {
			buildErr = fmt.Errorf("no invoice %s is on the register", reference)
		}
	})
	return code, buildErr
}

// handleQRImage serves the symbol on its own, so the page can show it in an
// img element without the payload going through the markup.
func (s *Server) handleQRImage(w http.ResponseWriter, r *http.Request) {
	code, err := s.code(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, code.SVG)
}

type ledgerResponse struct {
	DataFile string          `json:"dataFile"`
	Entries  []collect.Entry `json:"entries"`
	Says     string          `json:"says"`
}

func (s *Server) handleLedger(w http.ResponseWriter, r *http.Request) {
	out := ledgerResponse{
		DataFile: s.store.Path(),
		Entries:  []collect.Entry{},
		Says: "Every row ever appended, in order, including the ones that were later reversed or voided. " +
			"Nothing on this register is ever edited or deleted: a correction is a new row that names the row it supersedes.",
	}
	s.store.Read(func(l *collect.Ledger) { out.Entries = append(out.Entries, l.Entries...) })
	writeJSON(w, http.StatusOK, out)
}

// ---------- exports ----------

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	s.serveCSV(w, "ledger", func(write io.Writer) error {
		var err error
		s.store.Read(func(l *collect.Ledger) { err = collect.WriteLedgerCSV(write, l) })
		return err
	})
}

func (s *Server) handleBoardCSV(w http.ResponseWriter, r *http.Request) {
	board, err := s.board(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.serveCSV(w, "board", func(write io.Writer) error { return collect.WriteBoardCSV(write, board) })
}

func (s *Server) handleSpreadCSV(w http.ResponseWriter, r *http.Request) {
	spread, currency, err := s.spread(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.serveCSV(w, "spread", func(write io.Writer) error { return collect.WriteSpreadCSV(write, spread, currency) })
}

func (s *Server) handleDuesCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf", collect.DateOf(s.now()))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var states []collect.InvoiceState
	var summary collect.DuesSummary
	s.store.Read(func(l *collect.Ledger) {
		states = l.PendingDues(asOf)
		summary = l.SummariseDues(asOf)
	})
	s.serveCSV(w, "dues", func(write io.Writer) error { return collect.WriteDuesCSV(write, states, summary) })
}

// serveCSV sets the fixed filename — no customer name, invoice reference or
// payment reference ever goes into it — and streams the file.
func (s *Server) serveCSV(w http.ResponseWriter, kind string, write func(io.Writer) error) {
	name, err := collect.ExportFilename(kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the operator downloads it again.
	_ = write(w)
}

// ---------- writes ----------

// invoiceRequest is deliberately small. Note what is not here: no settlement
// state, no "paid" flag. An invoice is raised; money is recorded against it
// separately, by whoever took it.
type invoiceRequest struct {
	Actor    string `json:"actor"`
	Invoice  string `json:"invoice"`
	Customer string `json:"customer"`
	Amount   string `json:"amount"`
	RaisedOn string `json:"raisedOn"`
	DueOn    string `json:"dueOn"`
	Note     string `json:"note"`
}

func (s *Server) handleInvoice(w http.ResponseWriter, r *http.Request) {
	var in invoiceRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	raisedOn, err := collect.ParseDate(in.RaisedOn)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	dueOn, err := collect.ParseDate(in.DueOn)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var saved collect.Entry
	if err := s.store.Write(func(l *collect.Ledger) error {
		amount, err := collect.ParseAmount(in.Amount, l.Firm.Currency)
		if err != nil {
			return err
		}
		saved, err = l.Append(collect.Entry{
			Kind: collect.KindInvoice, Actor: in.Actor, Invoice: in.Invoice,
			Customer: in.Customer, Amount: &amount, RaisedOn: raisedOn, DueOn: dueOn, Note: in.Note,
		}, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.writeEntryResult(w, saved)
}

// collectionRequest is what a technician sends when they mark an invoice paid.
//
// THERE IS NO PAYEE FIELD HERE AND THERE WILL NOT BE ONE. The body is decoded
// with unknown fields disallowed, so a request that tries to add one is
// rejected rather than ignored — see TestACollectionRequestCannotCarryAPayee.
type collectionRequest struct {
	Actor       string `json:"actor"`
	Invoice     string `json:"invoice"`
	Amount      string `json:"amount"`
	Method      string `json:"method"`
	CollectedOn string `json:"collectedOn"`
	Evidence    string `json:"evidence"`
	Note        string `json:"note"`
}

func (s *Server) handleCollection(w http.ResponseWriter, r *http.Request) {
	var in collectionRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	method, err := collect.ParseMethod(in.Method)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	collectedOn, err := collect.ParseDate(in.CollectedOn)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var saved collect.Entry
	if err := s.store.Write(func(l *collect.Ledger) error {
		amount, err := collect.ParseAmount(in.Amount, l.Firm.Currency)
		if err != nil {
			return err
		}
		saved, err = l.Append(collect.Entry{
			Kind: collect.KindCollection, Actor: in.Actor, Invoice: in.Invoice, Amount: &amount,
			Method: method, CollectedOn: collectedOn, Evidence: in.Evidence, Note: in.Note,
		}, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.writeEntryResult(w, saved)
}

type correctionRequest struct {
	Actor      string `json:"actor"`
	Supersedes int    `json:"supersedes"`
	Reason     string `json:"reason"`
}

func (s *Server) handleReversal(w http.ResponseWriter, r *http.Request) {
	var in correctionRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved collect.Entry
	if err := s.store.Write(func(l *collect.Ledger) error {
		var err error
		saved, err = l.Append(collect.Entry{
			Kind: collect.KindReversal, Actor: in.Actor, Supersedes: in.Supersedes, Reason: in.Reason,
		}, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.writeEntryResult(w, saved)
}

type reconciliationRequest struct {
	Actor    string `json:"actor"`
	Confirms int    `json:"confirms"`
	Source   string `json:"source"`
	Note     string `json:"note"`
}

func (s *Server) handleReconciliation(w http.ResponseWriter, r *http.Request) {
	var in reconciliationRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved collect.Entry
	if err := s.store.Write(func(l *collect.Ledger) error {
		var err error
		saved, err = l.Append(collect.Entry{
			Kind: collect.KindReconciliation, Actor: in.Actor, Confirms: in.Confirms,
			Source: in.Source, Note: in.Note,
		}, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.writeEntryResult(w, saved)
}

type voidRequest struct {
	Actor   string `json:"actor"`
	Invoice string `json:"invoice"`
	Reason  string `json:"reason"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var in voidRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved collect.Entry
	if err := s.store.Write(func(l *collect.Ledger) error {
		var err error
		saved, err = l.Append(collect.Entry{
			Kind: collect.KindVoid, Actor: in.Actor, Invoice: in.Invoice, Reason: in.Reason,
		}, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.writeEntryResult(w, saved)
}

// entryResult carries the row that was appended and the invoice's state after
// it, so the interface can show an over-recorded invoice the moment it happens
// rather than waiting for somebody to look at the dues.
type entryResult struct {
	Entry   collect.Entry         `json:"entry"`
	Invoice *collect.InvoiceState `json:"invoice,omitempty"`
}

func (s *Server) writeEntryResult(w http.ResponseWriter, entry collect.Entry) {
	out := entryResult{Entry: entry}
	if entry.Invoice != "" {
		asOf := collect.DateOf(s.now())
		s.store.Read(func(l *collect.Ledger) {
			for _, state := range l.Invoices(asOf) {
				if strings.EqualFold(state.Invoice, entry.Invoice) {
					copied := state
					out.Invoice = &copied
					return
				}
			}
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutActor(w http.ResponseWriter, r *http.Request) {
	var in collect.Actor
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *collect.Ledger) error { return l.PutActor(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type firmRequest struct {
	Actor        string `json:"actor"`
	Name         string `json:"name"`
	Currency     string `json:"currency"`
	CategoryCode string `json:"categoryCode"`
	Terminal     string `json:"terminal"`
}

func (s *Server) handlePutFirm(w http.ResponseWriter, r *http.Request) {
	var in firmRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	currency, err := collect.ParseCurrency(in.Currency)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *collect.Ledger) error {
		actor, known := l.ActorNamed(in.Actor)
		if !known || actor.Role != collect.RoleOwner {
			return fmt.Errorf("only an owner changes the firm's settings")
		}
		// Changing the currency once money is on the register would make every
		// figure on it mean something different, so it is refused rather than
		// silently reinterpreting the ledger.
		if currency != l.Firm.Currency && len(l.Entries) > 0 {
			for _, entry := range l.Entries {
				if entry.Amount != nil {
					return fmt.Errorf("there are already %s amounts on the register; start a new data file rather than reinterpreting them as %s", l.Firm.Currency, currency)
				}
			}
		}
		if in.CategoryCode != "" && len(in.CategoryCode) != 4 {
			return fmt.Errorf("a merchant category code is four digits; %q is %d characters", in.CategoryCode, len(in.CategoryCode))
		}
		l.Firm.Name = strings.TrimSpace(in.Name)
		l.Firm.Currency = currency
		l.Firm.CategoryCode = strings.TrimSpace(in.CategoryCode)
		l.Firm.Terminal = strings.TrimSpace(in.Terminal)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type payeeRequest struct {
	Actor string             `json:"actor"`
	Rail  string             `json:"rail"`
	UPI   *collect.UPIPayee  `json:"upi,omitempty"`
	QRPH  *collect.QRPHPayee `json:"qrph,omitempty"`
}

// handlePutPayee is the only way the firm's payment details change, and it is
// the reason a technician cannot redirect a code: this is an owner-only path
// and it appends a row saying what changed.
func (s *Server) handlePutPayee(w http.ResponseWriter, r *http.Request) {
	var in payeeRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rail, err := collect.ParseRail(in.Rail)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *collect.Ledger) error {
		switch rail {
		case collect.RailUPI:
			if in.UPI == nil {
				return fmt.Errorf("no UPI payee was given")
			}
			return l.SetUPIPayee(*in.UPI, in.Actor, s.now())
		case collect.RailQRPH:
			if in.QRPH == nil {
				return fmt.Errorf("no QR Ph merchant identity was given")
			}
			return l.SetQRPHPayee(*in.QRPH, in.Actor, s.now())
		}
		return fmt.Errorf("%q is not a rail", rail)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type proofRequest struct {
	Actor  string `json:"actor"`
	Rail   string `json:"rail"`
	App    string `json:"app"`
	Proven bool   `json:"proven"`
}

// handlePutProof records that somebody opened one of this tool's codes with a
// real payment application and it was accepted. Until that is recorded, the
// interface stamps every code of that rail UNVERIFIED, because this tool's
// payload layouts could not be checked against the published specifications.
func (s *Server) handlePutProof(w http.ResponseWriter, r *http.Request) {
	var in proofRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rail, err := collect.ParseRail(in.Rail)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *collect.Ledger) error {
		actor, known := l.ActorNamed(in.Actor)
		if !known || actor.Role != collect.RoleOwner {
			return fmt.Errorf("only an owner records that a code was tested")
		}
		stamp := collect.ProofStamp{}
		if in.Proven {
			if strings.TrimSpace(in.App) == "" {
				return fmt.Errorf("name the application you scanned it with — a test nobody can repeat is not a test")
			}
			stamp = collect.ProofStamp{
				Proven: true, On: collect.DateOf(s.now()), By: actor.Name, App: strings.TrimSpace(in.App),
			}
		}
		switch rail {
		case collect.RailUPI:
			l.Firm.UPIProven = stamp
		case collect.RailQRPH:
			l.Firm.QRPHProven = stamp
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func dateParam(r *http.Request, name string, fallback collect.Date) (collect.Date, error) {
	raw := r.URL.Query().Get(name)
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	parsed, err := collect.ParseDate(raw)
	if err != nil {
		return collect.Date{}, err
	}
	if parsed.Zero() {
		return fallback, nil
	}
	return parsed, nil
}

// decodeBody reads a request body, refusing fields the type does not have. That
// refusal is load-bearing: a request trying to smuggle a payee into a
// collection is rejected rather than quietly ignored.
func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
