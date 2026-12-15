package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/upi-qrph-collection-board/internal/collect"
)

// newTestServer builds a server over a data file in the test's own temporary
// directory, with a fixed clock so recorded times are predictable.
func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "collection-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>test</title>")}}
	server := NewServer(store, fs.FS(ui))
	server.now = func() time.Time { return time.Date(2026, time.December, 10, 17, 0, 0, 0, time.UTC) }

	// A roster and a payee, as an owner would set up on the first run.
	if err := store.Write(func(l *collect.Ledger) error {
		for _, actor := range []collect.Actor{
			{Name: "Priya", Role: collect.RoleOwner, Active: true},
			{Name: "Ramesh", Role: collect.RoleTechnician, Active: true},
		} {
			if err := l.PutActor(actor); err != nil {
				return err
			}
		}
		return l.SetUPIPayee(collect.UPIPayee{VPA: "acmefield.pay@hdfcbank", Name: "ACME FIELD SERVICES"}, "Priya", server.now())
	}); err != nil {
		t.Fatal(err)
	}
	return server, path
}

// call sends a request and returns the status and the decoded body.
func call(t *testing.T, server *Server, method, target, body string) (int, map[string]any) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, target, reader)
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)

	out := map[string]any{}
	if strings.Contains(recorder.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s returned %d with a body that is not JSON: %s", method, target, recorder.Code, recorder.Body.String())
		}
	}
	return recorder.Code, out
}

func mustCall(t *testing.T, server *Server, method, target, body string) map[string]any {
	t.Helper()
	status, out := call(t, server, method, target, body)
	if status != http.StatusOK {
		t.Fatalf("%s %s returned %d: %v", method, target, status, out["error"])
	}
	return out
}

func seedInvoiceAndCollection(t *testing.T, server *Server) {
	t.Helper()
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-2026-0188","customer":"Mrs Nair","amount":"1200.00","raisedOn":"2026-12-10","dueOn":"2026-12-17","note":""}`)
	mustCall(t, server, "POST", "/api/collection",
		`{"actor":"Ramesh","invoice":"INV-2026-0188","amount":"1200.00","method":"cash","collectedOn":"2026-12-10","evidence":"receipt 441","note":""}`)
}

// TestACollectionRequestCannotCarryAPayee is the brief's requirement, tested at
// the boundary a technician's browser actually talks to. A request that tries
// to name a payee is refused outright rather than having the field ignored,
// because an ignored field is a field somebody thinks worked.
func TestACollectionRequestCannotCarryAPayee(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-1","customer":"Mrs Nair","amount":"1200.00","raisedOn":"2026-12-10","dueOn":"","note":""}`)

	for _, body := range []string{
		`{"actor":"Ramesh","invoice":"INV-1","amount":"1200.00","method":"upi","collectedOn":"2026-12-10","evidence":"UPI-1","pa":"ramesh.personal@okaxis"}`,
		`{"actor":"Ramesh","invoice":"INV-1","amount":"1200.00","method":"upi","collectedOn":"2026-12-10","evidence":"UPI-1","payee":"ramesh.personal@okaxis"}`,
		`{"actor":"Ramesh","invoice":"INV-1","amount":"1200.00","method":"upi","collectedOn":"2026-12-10","evidence":"UPI-1","vpa":"ramesh.personal@okaxis"}`,
	} {
		status, out := call(t, server, "POST", "/api/collection", body)
		if status == http.StatusOK {
			t.Errorf("a collection carrying a payee was accepted: %s", body)
			continue
		}
		if !strings.Contains(out["error"].(string), "could not read the request") {
			t.Errorf("the refusal does not name the unknown field: %v", out["error"])
		}
	}
}

// TestAQRCodeRequestNamesOnlyAnInvoiceAndARail: the only inputs to a code are
// which invoice and which rail, so there is nothing for a technician to point
// at their own account.
func TestAQRCodeRequestNamesOnlyAnInvoiceAndARail(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-2","customer":"Mrs Nair","amount":"1200.00","raisedOn":"2026-12-10","dueOn":"","note":""}`)

	// Every attempt to supply a payee in the query is simply not read: the
	// payload still pays the firm.
	for _, target := range []string{
		"/api/code?invoice=INV-2&rail=upi",
		"/api/code?invoice=INV-2&rail=upi&pa=ramesh.personal@okaxis",
		"/api/code?invoice=INV-2&rail=upi&payee=ramesh.personal@okaxis&pn=Ramesh",
	} {
		out := mustCall(t, server, "GET", target, "")
		payload, _ := out["payload"].(string)
		if !strings.Contains(payload, "pa=acmefield.pay%40hdfcbank") {
			t.Errorf("%s produced a payload that does not pay the firm: %s", target, payload)
		}
		if strings.Contains(payload, "ramesh.personal") {
			t.Errorf("%s got a technician's address into the payload: %s", target, payload)
		}
	}

	// An unknown rail is refused rather than defaulted.
	if status, _ := call(t, server, "GET", "/api/code?invoice=INV-2&rail=gcash", ""); status != http.StatusBadRequest {
		t.Errorf("an unknown rail returned %d", status)
	}
	// An invoice nobody raised is a loud miss, not an empty code.
	status, out := call(t, server, "GET", "/api/code?invoice=NOT-THERE&rail=upi", "")
	if status != http.StatusBadRequest || !strings.Contains(out["error"].(string), "is on the register") {
		t.Errorf("an unknown invoice returned %d: %v", status, out["error"])
	}
}

func TestTheQRImageIsAnSVG(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-3","customer":"C","amount":"1200.00","raisedOn":"2026-12-10","dueOn":"","note":""}`)

	request := httptest.NewRequest("GET", "/api/qr.svg?invoice=INV-3&rail=upi", nil)
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("the image returned %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/svg+xml") {
		t.Errorf("the image is served as %q", got)
	}
	if !strings.Contains(recorder.Body.String(), "<svg") {
		t.Errorf("the body is not an SVG: %.60s", recorder.Body.String())
	}
}

// TestTheWholeDoorstepRound walks the flow a firm actually uses, through the
// API, and checks the board and the dues come out of it.
func TestTheWholeDoorstepRound(t *testing.T) {
	server, path := newTestServer(t)
	seedInvoiceAndCollection(t, server)

	// A second invoice nobody has recorded anything against.
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-2026-0189","customer":"Mr Dizon","amount":"800.00","raisedOn":"2026-12-10","dueOn":"2026-12-11","note":""}`)

	board := mustCall(t, server, "GET", "/api/board?on=2026-12-10", "")
	totals := board["totals"].(map[string]any)
	cash := totals["cash"].(map[string]any)
	if cash["minor"].(float64) != 120000 {
		t.Errorf("the day's cash is %v paise", cash["minor"])
	}
	if !strings.Contains(board["says"].(string), "Not confirmed received") {
		t.Errorf("the board overclaims: %s", board["says"])
	}

	dues := mustCall(t, server, "GET", "/api/dues?asOf=2026-12-12", "")
	pending := dues["pending"].([]any)
	if len(pending) != 1 {
		t.Fatalf("%d invoices are pending", len(pending))
	}
	first := pending[0].(map[string]any)
	if first["invoice"] != "INV-2026-0189" {
		t.Errorf("the pending invoice is %v", first["invoice"])
	}
	if !strings.Contains(first["says"].(string), "NOT the same as the customer not having paid") {
		t.Errorf("the pending invoice reads as unpaid: %s", first["says"])
	}

	// The data file is on disk, owner-readable only, and holds the rows.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file is mode %04o; it holds customer names", mode)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows int
	reopened.Read(func(l *collect.Ledger) { rows = len(l.Entries) })
	if rows != 4 { // payee change, two invoices, one collection
		t.Errorf("the reopened file has %d rows", rows)
	}
}

// TestTheRecordedTimeComesFromTheToolAndTheCollectedDateFromThePerson.
func TestTheRecordedTimeComesFromTheToolAndTheCollectedDateFromThePerson(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-4","customer":"C","amount":"500.00","raisedOn":"2026-12-05","dueOn":"","note":""}`)
	out := mustCall(t, server, "POST", "/api/collection",
		`{"actor":"Ramesh","invoice":"INV-4","amount":"500.00","method":"cash","collectedOn":"2026-12-06","evidence":"","note":""}`)

	entry := out["entry"].(map[string]any)
	if entry["collectedOn"] != "2026-12-06" {
		t.Errorf("the asserted date came back as %v", entry["collectedOn"])
	}
	recorded, ok := entry["recordedAt"].(string)
	if !ok || !strings.HasPrefix(recorded, "2026-12-10T17:00:00") {
		t.Errorf("the recording time is %v, not the tool's clock", entry["recordedAt"])
	}
}

// TestOverRecordingIsReportedOnTheSpot: the response to the collection that
// breaks an invoice says so, rather than leaving it to be found later.
func TestOverRecordingIsReportedOnTheSpot(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-5","customer":"C","amount":"500.00","raisedOn":"2026-12-10","dueOn":"","note":""}`)
	mustCall(t, server, "POST", "/api/collection",
		`{"actor":"Ramesh","invoice":"INV-5","amount":"500.00","method":"cash","collectedOn":"2026-12-10","evidence":"","note":""}`)
	out := mustCall(t, server, "POST", "/api/collection",
		`{"actor":"Priya","invoice":"INV-5","amount":"500.00","method":"cash","collectedOn":"2026-12-10","evidence":"","note":""}`)

	invoice := out["invoice"].(map[string]any)
	if invoice["settlement"] != string(collect.SettlementOverRecorded) {
		t.Errorf("the invoice came back as %v", invoice["settlement"])
	}
	if !strings.Contains(invoice["says"].(string), "Something is wrong") {
		t.Errorf("the response does not say something is wrong: %s", invoice["says"])
	}
}

// TestRoleRulesHoldAtTheAPI.
func TestRoleRulesHoldAtTheAPI(t *testing.T) {
	server, _ := newTestServer(t)
	seedInvoiceAndCollection(t, server)

	cases := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{"a technician changing the payee", "PUT", "/api/payee",
			`{"actor":"Ramesh","rail":"upi","upi":{"vpa":"ramesh.personal@okaxis","name":"Ramesh"}}`},
		{"a technician reconciling", "POST", "/api/reconciliation",
			`{"actor":"Ramesh","confirms":4,"source":"I counted it","note":""}`},
		{"a technician voiding", "POST", "/api/void",
			`{"actor":"Ramesh","invoice":"INV-2026-0188","reason":"mistake"}`},
		{"a technician changing the firm", "PUT", "/api/firm",
			`{"actor":"Ramesh","name":"Ramesh Services","currency":"INR","categoryCode":"","terminal":""}`},
		{"a technician recording a code test", "PUT", "/api/proof",
			`{"actor":"Ramesh","rail":"upi","app":"PhonePe","proven":true}`},
		{"somebody not on the roster", "POST", "/api/collection",
			`{"actor":"Nobody","invoice":"INV-2026-0188","amount":"1.00","method":"cash","collectedOn":"2026-12-10","evidence":"","note":""}`},
	}
	for _, c := range cases {
		if status, out := call(t, server, c.method, c.target, c.body); status == http.StatusOK {
			t.Errorf("%s was allowed", c.name)
		} else if out["error"] == nil {
			t.Errorf("%s was refused without saying why", c.name)
		}
	}

	// The firm's address is untouched by all of that.
	state := mustCall(t, server, "GET", "/api/state", "")
	firm := state["firm"].(map[string]any)
	upi := firm["upi"].(map[string]any)
	if upi["vpa"] != "acmefield.pay@hdfcbank" {
		t.Errorf("the firm's address is now %v", upi["vpa"])
	}
}

// TestRecordingACodeTestChangesTheWarningAndAPayeeChangeTakesItBack.
func TestRecordingACodeTestChangesTheWarningAndAPayeeChangeTakesItBack(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "POST", "/api/invoice",
		`{"actor":"Priya","invoice":"INV-6","customer":"C","amount":"100.00","raisedOn":"2026-12-10","dueOn":"","note":""}`)

	code := mustCall(t, server, "GET", "/api/code?invoice=INV-6&rail=upi", "")
	if !warningsSay(code, "UNVERIFIED LAYOUT") {
		t.Error("a fresh install does not stamp its codes unverified")
	}

	// A proof with no application named is refused: a test nobody can repeat is
	// not a test.
	if status, _ := call(t, server, "PUT", "/api/proof", `{"actor":"Priya","rail":"upi","app":"","proven":true}`); status == http.StatusOK {
		t.Error("a proof with no application named was accepted")
	}
	mustCall(t, server, "PUT", "/api/proof", `{"actor":"Priya","rail":"upi","app":"PhonePe","proven":true}`)

	code = mustCall(t, server, "GET", "/api/code?invoice=INV-6&rail=upi", "")
	if warningsSay(code, "UNVERIFIED LAYOUT") {
		t.Error("the unverified stamp survived a recorded test")
	}
	if !warningsSay(code, "not a certification") {
		t.Error("a recorded test is overclaimed")
	}

	// Changing the address makes the old test meaningless, so the stamp goes.
	mustCall(t, server, "PUT", "/api/payee", `{"actor":"Priya","rail":"upi","upi":{"vpa":"newaccount.pay@icici","name":"ACME FIELD SERVICES"}}`)
	code = mustCall(t, server, "GET", "/api/code?invoice=INV-6&rail=upi", "")
	if !warningsSay(code, "UNVERIFIED LAYOUT") {
		t.Error("the stamp survived a payee change")
	}
}

func warningsSay(code map[string]any, phrase string) bool {
	warnings, ok := code["warnings"].([]any)
	if !ok {
		return false
	}
	for _, warning := range warnings {
		if text, ok := warning.(string); ok && strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// TestExportFilenamesGiveNothingAway: no customer name, invoice reference or
// payment reference in a filename that lands in a downloads folder.
func TestExportFilenamesGiveNothingAway(t *testing.T) {
	server, _ := newTestServer(t)
	seedInvoiceAndCollection(t, server)

	for target, want := range map[string]string{
		"/api/collection-ledger.csv":              "collection-ledger.csv",
		"/api/collection-board.csv?on=2026-12-10": "collection-board.csv",
		"/api/collection-spread.csv":              "collection-spread.csv",
		"/api/pending-dues.csv":                   "pending-dues.csv",
	} {
		request := httptest.NewRequest("GET", target, nil)
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", target, recorder.Code, recorder.Body.String())
		}
		disposition := recorder.Header().Get("Content-Disposition")
		if !strings.Contains(disposition, `filename="`+want+`"`) {
			t.Errorf("%s is served as %q", target, disposition)
		}
		for _, leak := range []string{"INV-2026-0188", "Nair", "441"} {
			if strings.Contains(disposition, leak) {
				t.Errorf("%s leaks %q in its filename", target, leak)
			}
		}
		// The body does carry the detail — it is the operator's own data, going
		// to the operator's own machine.
		if target == "/api/collection-ledger.csv" && !strings.Contains(recorder.Body.String(), "INV-2026-0188") {
			t.Error("the ledger export does not hold the register")
		}
	}
}

// TestTheLedgerExportCarriesBothFormsOfEveryAmount: the integer minor units for
// arithmetic and the major-unit string for reading.
func TestTheLedgerExportCarriesBothFormsOfEveryAmount(t *testing.T) {
	server, _ := newTestServer(t)
	seedInvoiceAndCollection(t, server)

	request := httptest.NewRequest("GET", "/api/collection-ledger.csv", nil)
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	body := recorder.Body.String()
	for _, want := range []string{"amount_minor", "minor_unit", "120000", "1200.00", "paise", "recorded_at", "collected_on"} {
		if !strings.Contains(body, want) {
			t.Errorf("the export does not carry %q", want)
		}
	}
}

func TestBadDatesAndBadBodiesAreRefusedLoudly(t *testing.T) {
	server, _ := newTestServer(t)
	cases := []struct{ method, target, body string }{
		{"GET", "/api/board?on=not-a-date", ""},
		{"GET", "/api/dues?asOf=31-12-2026", ""},
		{"GET", "/api/spread?from=2020-01-01&to=2026-12-10", ""},
		{"POST", "/api/invoice", `{`},
		{"POST", "/api/invoice", `{"actor":"Priya","invoice":"X","customer":"C","amount":"12.345","raisedOn":"","dueOn":"","note":""}`},
		{"POST", "/api/collection", `{"actor":"Ramesh","invoice":"X","amount":"1.00","method":"— pick one —","collectedOn":"2026-12-10","evidence":"","note":""}`},
		{"PUT", "/api/firm", `{"actor":"Priya","name":"A","currency":"USD","categoryCode":"","terminal":""}`},
		{"PUT", "/api/actor", `{"name":"X","role":"admin","active":true}`},
	}
	for _, c := range cases {
		status, out := call(t, server, c.method, c.target, c.body)
		if status == http.StatusOK {
			t.Errorf("%s %s %s was accepted", c.method, c.target, c.body)
			continue
		}
		if out["error"] == nil || out["error"] == "" {
			t.Errorf("%s %s was refused with no explanation", c.method, c.target)
		}
	}
}

// TestAnUnreadableDataFileStopsTheTool: a ledger that will not parse is not an
// empty ledger, and starting as though it were would show somebody a register
// with nothing in it.
func TestAnUnreadableDataFileStopsTheTool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt data file was opened as an empty register")
	} else if !strings.Contains(err.Error(), "rather than show you an empty register") {
		t.Errorf("the error does not explain itself: %v", err)
	}
}

func TestTheStateCarriesTheCaveat(t *testing.T) {
	server, _ := newTestServer(t)
	state := mustCall(t, server, "GET", "/api/state", "")
	caveat := state["caveat"].(string)
	for _, phrase := range []string{"cannot see whether money arrived", "no network call of any kind", "never a confirmed receipt"} {
		if !strings.Contains(caveat, phrase) {
			t.Errorf("the caveat does not say %q: %s", phrase, caveat)
		}
	}
	if state["dataFile"] == "" {
		t.Error("the interface is not told which file it is reading")
	}
}

// TestTheCurrencyCannotBeSwitchedUnderAnExistingRegister.
func TestTheCurrencyCannotBeSwitchedUnderAnExistingRegister(t *testing.T) {
	server, _ := newTestServer(t)
	// Before any money, it can change.
	mustCall(t, server, "PUT", "/api/firm", `{"actor":"Priya","name":"ACME","currency":"PHP","categoryCode":"7223","terminal":"T1"}`)
	mustCall(t, server, "PUT", "/api/firm", `{"actor":"Priya","name":"ACME","currency":"INR","categoryCode":"7223","terminal":"T1"}`)

	seedInvoiceAndCollection(t, server)
	status, out := call(t, server, "PUT", "/api/firm", `{"actor":"Priya","name":"ACME","currency":"PHP","categoryCode":"","terminal":""}`)
	if status == http.StatusOK {
		t.Fatal("the currency was switched under a register that already holds rupees")
	}
	if !strings.Contains(out["error"].(string), "start a new data file") {
		t.Errorf("the refusal does not say what to do: %v", out["error"])
	}
}
