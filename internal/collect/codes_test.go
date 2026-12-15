package collect

import (
	"net/url"
	"strings"
	"testing"
)

// TestQRCarriesTheFirmsPayeeAndNothingElse is the test the brief asks for: a
// technician must not be able to substitute their own address into a generated
// code.
//
// The structural answer is that CodeFor takes a Firm and an invoice and has no
// parameter for a payee at all, so there is nothing for a technician to supply.
// This test pins the consequence: whatever is on the invoice — a customer name
// that looks like an address, a reference with a payee parameter in it — the
// payload still pays the firm.
func TestQRCarriesTheFirmsPayeeAndNothingElse(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV&pa=thief@okaxis", "ramesh.personal@okaxis", "1200.00", 3)
	state := stateOf(t, ledger, "INV&pa=thief@okaxis", on(3))

	code, err := CodeFor(ledger.Firm, state, RailUPI)
	if err != nil {
		t.Fatal(err)
	}

	parsed, err := url.Parse(code.Payload)
	if err != nil {
		t.Fatalf("the payload does not parse: %v", err)
	}
	values := parsed.Query()
	if got := values.Get("pa"); got != "acmefield.pay@hdfcbank" {
		t.Errorf("the code pays %q, not the firm", got)
	}
	if len(values["pa"]) != 1 {
		t.Errorf("the payload carries %d payee parameters", len(values["pa"]))
	}
	if got := values.Get("pn"); got != "ACME FIELD SERVICES" {
		t.Errorf("the payee name is %q", got)
	}
	if strings.Contains(code.Payload, "thief@okaxis") && !strings.Contains(code.Payload, "%") {
		t.Errorf("an address from the invoice reference went into the payload unencoded: %s", code.Payload)
	}
	if !strings.Contains(code.Payee, "acmefield.pay@hdfcbank") {
		t.Errorf("the code does not show where the money goes: %q", code.Payee)
	}
}

// TestCodeForHasNoPayeeParameter is the structural half, asserted by the only
// means a test has: building the same code twice from the same firm must give
// the same payee however the caller varies everything else it can vary.
func TestCodeForHasNoPayeeParameter(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "A-1", "Mrs Nair", "1200.00", 3)
	invoice(t, ledger, "A-2", "Mr Dizon", "90.00", 3)

	first, err := CodeFor(ledger.Firm, stateOf(t, ledger, "A-1", on(3)), RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CodeFor(ledger.Firm, stateOf(t, ledger, "A-2", on(3)), RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	if first.Payee != second.Payee {
		t.Errorf("two invoices produced two payees: %q and %q", first.Payee, second.Payee)
	}

	// A caller who hands in a doctored InvoiceState still cannot move the money:
	// the state carries no payee either.
	doctored := stateOf(t, ledger, "A-1", on(3))
	doctored.Customer = "pa=thief@okaxis"
	doctored.Note = "pa=thief@okaxis"
	third, err := CodeFor(ledger.Firm, doctored, RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	if third.Payee != first.Payee {
		t.Errorf("a doctored invoice moved the payee to %q", third.Payee)
	}
}

// TestNoCodeWithoutAPayee: a code drawn before an owner has set the firm's
// details would pay nobody, and silently producing one is worse than refusing.
func TestNoCodeWithoutAPayee(t *testing.T) {
	ledger := New()
	ledger.Firm.Currency = INR
	if err := ledger.PutActor(Actor{Name: "Priya (owner)", Role: RoleOwner, Active: true}); err != nil {
		t.Fatal(err)
	}
	invoice(t, ledger, "NOPAYEE", "C", "100.00", 3)
	_, err := CodeFor(ledger.Firm, stateOf(t, ledger, "NOPAYEE", on(3)), RailUPI)
	if err == nil {
		t.Fatal("a code was drawn with no payee set")
	}
	if !strings.Contains(err.Error(), "no UPI address is set") {
		t.Errorf("the error does not say what is missing: %v", err)
	}

	ledger.Firm.Currency = PHP
	if _, err := CodeFor(ledger.Firm, InvoiceState{Invoice: "X", Outstanding: FromMinor(100, PHP)}, RailQRPH); err == nil ||
		!strings.Contains(err.Error(), "no QR Ph merchant identity") {
		t.Errorf("a QR Ph code with no merchant identity gave %v", err)
	}
}

// TestEveryCodeCarriesTheWarningThatItProvesNothing.
func TestEveryCodeCarriesTheWarningThatItProvesNothing(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "W-1", "C", "1200.00", 3)
	code, err := CodeFor(ledger.Firm, stateOf(t, ledger, "W-1", on(3)), RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	if len(code.Warnings) < 2 {
		t.Fatalf("a code came with %d warnings", len(code.Warnings))
	}
	joined := strings.Join(code.Warnings, " ")
	for _, phrase := range []string{
		"Showing this code does not collect anything",
		"makes no network call of any kind",
		"UNVERIFIED LAYOUT",
		"Scan this code once with a real payment application",
	} {
		if !strings.Contains(joined, phrase) {
			t.Errorf("the warnings do not say %q: %s", phrase, joined)
		}
	}

	// Once somebody has actually tested a code, the wording changes to say what
	// they did — and no further.
	ledger.Firm.UPIProven = ProofStamp{Proven: true, On: on(2), By: "Priya (owner)", App: "PhonePe"}
	code, err = CodeFor(ledger.Firm, stateOf(t, ledger, "W-1", on(3)), RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(code.Warnings, " ")
	if strings.Contains(joined, "UNVERIFIED LAYOUT") {
		t.Error("the unverified stamp survived a recorded test")
	}
	if !strings.Contains(joined, "one person's test of one code, not a certification") {
		t.Errorf("a recorded test is overclaimed: %s", joined)
	}
}

// TestTheCodeIsForWhatIsOutstanding, not for the invoice total, so a customer
// paying the balance after a part payment scans the right amount.
func TestTheCodeIsForWhatIsOutstanding(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "PART-2", "C", "1000.00", 3)
	collection(t, ledger, "PART-2", "Ramesh", "400.00", MethodCash, 3, "")

	code, err := CodeFor(ledger.Firm, stateOf(t, ledger, "PART-2", on(3)), RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	if code.Amount.Minor != 60000 {
		t.Errorf("the code is for %s, want ₹600.00", code.Amount)
	}
	if !strings.Contains(code.Payload, "am=600.00") {
		t.Errorf("the payload amount is wrong: %s", code.Payload)
	}

	// Nothing outstanding, nothing to draw.
	collection(t, ledger, "PART-2", "Ramesh", "600.00", MethodCash, 3, "")
	if _, err := CodeFor(ledger.Firm, stateOf(t, ledger, "PART-2", on(3)), RailUPI); err == nil {
		t.Error("a code was drawn for an invoice with nothing outstanding")
	}
}

func TestTheSymbolIsDrawnAndIsAnSVG(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "SVG-1", "C", "1200.00", 3)
	code, err := CodeFor(ledger.Firm, stateOf(t, ledger, "SVG-1", on(3)), RailUPI)
	if err != nil {
		t.Fatal(err)
	}
	if code.Version < 1 || code.Version > 15 {
		t.Errorf("the symbol is version %d", code.Version)
	}
	if !strings.HasPrefix(code.SVG, `<?xml`) || !strings.Contains(code.SVG, "<svg") {
		t.Errorf("the symbol is not an SVG document: %.60s", code.SVG)
	}
	if strings.Contains(code.SVG, "style=") {
		t.Error("the symbol carries a style attribute")
	}
	if !strings.Contains(code.SVG, "UPI payment code for invoice SVG-1") {
		t.Error("the symbol has no accessible label")
	}
}

func TestRailsFollowTheCurrency(t *testing.T) {
	if got := RailsFor(INR); len(got) != 1 || got[0] != RailUPI {
		t.Errorf("the rupee rails are %v", got)
	}
	if got := RailsFor(PHP); len(got) != 1 || got[0] != RailQRPH {
		t.Errorf("the peso rails are %v", got)
	}
	if got := RailsFor("USD"); len(got) != 0 {
		t.Errorf("an unknown currency offered %v", got)
	}
	for _, bad := range []string{"", "gcash", "UPI PAY", "paytm"} {
		if _, err := ParseRail(bad); err == nil {
			t.Errorf("%q was accepted as a rail", bad)
		}
	}
}

// TestAPesoFirmGetsAQRPHCodeAndNotAUPIOne.
func TestAPesoFirmGetsAQRPHCodeAndNotAUPIOne(t *testing.T) {
	ledger := New()
	ledger.Firm.Currency = PHP
	ledger.Firm.Name = "ACME Field Services"
	if err := ledger.PutActor(Actor{Name: "Priya (owner)", Role: RoleOwner, Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SetQRPHPayee(QRPHPayee{
		AccountTemplate: "28", MerchantName: "ACME FIELD", MerchantCity: "QUEZON CITY",
		AccountObjects: []QRPHObject{{ID: "00", Value: "ph.ppmi.p2m"}, {ID: "01", Value: "123456789012"}},
	}, "Priya (owner)", at(1, 9)); err != nil {
		t.Fatal(err)
	}
	invoice(t, ledger, "PH-1", "Mr Cruz", "1250.00", 3)
	state := stateOf(t, ledger, "PH-1", on(3))

	code, err := CodeFor(ledger.Firm, state, RailQRPH)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(code.Payload, "000201010212") {
		t.Errorf("the payload is not a dynamic QR Ph one: %.20s", code.Payload)
	}
	if !strings.Contains(code.Payload, "54071250.00") || !strings.Contains(code.Payload, "5303608") {
		t.Errorf("the payload amount or currency is wrong: %s", code.Payload)
	}
	body := code.Payload[:len(code.Payload)-4]
	if CRCHex([]byte(body)) != code.Payload[len(code.Payload)-4:] {
		t.Error("the payload's checksum does not check out")
	}

	// A peso invoice on the UPI rail must be refused, not silently converted.
	if _, err := CodeFor(ledger.Firm, state, RailUPI); err == nil {
		t.Error("a peso invoice was given a UPI code")
	}
}
