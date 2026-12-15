package collect

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// at builds a fixed instant, so the tests never depend on when they run.
func at(day int, hour int) time.Time {
	return time.Date(2026, time.December, day, hour, 30, 0, 0, time.UTC)
}

func on(day int) Date { return NewDate(2026, time.December, day) }

// testLedger is a firm with a roster and a payee, ready for entries.
func testLedger(t *testing.T) *Ledger {
	t.Helper()
	ledger := New()
	ledger.Firm.Name = "ACME Field Services"
	ledger.Firm.Currency = INR
	for _, actor := range []Actor{
		{Name: "Priya (owner)", Role: RoleOwner, Active: true},
		{Name: "Ramesh", Role: RoleTechnician, Active: true},
		{Name: "Suresh", Role: RoleTechnician, Active: true},
		{Name: "Gone Away", Role: RoleTechnician, Active: false},
	} {
		if err := ledger.PutActor(actor); err != nil {
			t.Fatal(err)
		}
	}
	if err := ledger.SetUPIPayee(UPIPayee{VPA: "acmefield.pay@hdfcbank", Name: "ACME FIELD SERVICES"}, "Priya (owner)", at(1, 9)); err != nil {
		t.Fatal(err)
	}
	return ledger
}

// invoice appends an invoice and fails the test if it is refused.
func invoice(t *testing.T, ledger *Ledger, reference, customer, amount string, day int) Entry {
	t.Helper()
	parsed, err := ParseAmount(amount, ledger.Firm.Currency)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := ledger.Append(Entry{
		Kind: KindInvoice, Actor: "Priya (owner)", Invoice: reference, Customer: customer,
		Amount: &parsed, RaisedOn: on(day), DueOn: on(day + 7),
	}, at(day, 9))
	if err != nil {
		t.Fatalf("invoice %s: %v", reference, err)
	}
	return entry
}

// collection appends a collection and fails the test if it is refused.
func collection(t *testing.T, ledger *Ledger, reference, actor, amount string, method Method, day int, evidence string) Entry {
	t.Helper()
	parsed, err := ParseAmount(amount, ledger.Firm.Currency)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: actor, Invoice: reference, Amount: &parsed,
		Method: method, CollectedOn: on(day), Evidence: evidence,
	}, at(day, 17))
	if err != nil {
		t.Fatalf("collection on %s: %v", reference, err)
	}
	return entry
}

// TestTheRegisterIsAppendOnly is the heart of it. After a correction, the row
// that was corrected must be byte-for-byte what it was when it was written, and
// the register must only ever have grown.
func TestTheRegisterIsAppendOnly(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-1", "Mrs Nair", "1200.00", 3)
	original := collection(t, ledger, "INV-1", "Ramesh", "1200.00", MethodCash, 3, "")

	before, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	countBefore := len(ledger.Entries)

	if _, err := ledger.Append(Entry{
		Kind: KindReversal, Actor: "Priya (owner)", Supersedes: original.Seq,
		Reason: "Ramesh entered it twice",
	}, at(4, 10)); err != nil {
		t.Fatal(err)
	}

	if len(ledger.Entries) != countBefore+1 {
		t.Fatalf("the register went from %d rows to %d; a correction must add a row", countBefore, len(ledger.Entries))
	}
	stored, found := ledger.EntryAt(original.Seq)
	if !found {
		t.Fatal("the reversed row is no longer on the register")
	}
	after, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("the reversed row was changed\nbefore %s\nafter  %s", before, after)
	}
}

// TestRecordingTimeIsNotSuppliedAndTheAssertedDateIs: the two instants are
// separate fields and the operator only controls one of them.
func TestRecordingTimeIsNotSuppliedAndTheAssertedDateIs(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-2", "Mr Dizon", "900.00", 5)

	amount, _ := ParseAmount("900.00", INR)
	// A caller trying to set the recording time: it is overwritten.
	entry, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-2", Amount: &amount,
		Method: MethodCash, CollectedOn: on(5),
		RecordedAt: time.Date(1999, time.January, 1, 0, 0, 0, 0, time.UTC),
	}, at(8, 11))
	if err != nil {
		t.Fatal(err)
	}
	if entry.RecordedAt.Year() != 2026 || entry.RecordedAt.Day() != 8 {
		t.Errorf("the recording time was taken from the caller: %s", entry.RecordedAt)
	}
	if !entry.CollectedOn.Equal(on(5)) {
		t.Errorf("the asserted collection date was changed to %s", entry.CollectedOn)
	}
	if DateOf(entry.RecordedAt).Equal(entry.CollectedOn) {
		t.Error("the test is not exercising the difference between the two dates")
	}
}

func TestBackDatingAndForwardDatingAreRefused(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-3", "Mrs Nair", "500.00", 10)
	amount, _ := ParseAmount("500.00", INR)

	// Money said to have changed hands tomorrow.
	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-3", Amount: &amount,
		Method: MethodCash, CollectedOn: on(12),
	}, at(11, 9)); err == nil {
		t.Error("a collection dated after today was accepted")
	}

	// Money said to have changed hands before the invoice existed.
	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-3", Amount: &amount,
		Method: MethodCash, CollectedOn: on(9),
	}, at(11, 9)); err == nil {
		t.Error("a collection dated before the invoice was raised was accepted")
	}

	// An invoice dated in the future.
	future, _ := ParseAmount("100.00", INR)
	if _, err := ledger.Append(Entry{
		Kind: KindInvoice, Actor: "Priya (owner)", Invoice: "INV-4", Customer: "X",
		Amount: &future, RaisedOn: on(20),
	}, at(11, 9)); err == nil {
		t.Error("an invoice dated in the future was accepted")
	}
}

func TestOnlyPeopleOnTheRosterCanRecordAnything(t *testing.T) {
	ledger := testLedger(t)
	amount, _ := ParseAmount("100.00", INR)
	for _, actor := range []string{"", "Nobody", "Gone Away"} {
		_, err := ledger.Append(Entry{
			Kind: KindInvoice, Actor: actor, Invoice: "INV-X" + actor, Customer: "C",
			Amount: &amount, RaisedOn: on(3),
		}, at(3, 9))
		if err == nil {
			t.Errorf("an entry under the name %q was accepted", actor)
		}
	}
	// The roster's own spelling wins, so the board groups by one name.
	entry, err := ledger.Append(Entry{
		Kind: KindInvoice, Actor: "ramesh", Invoice: "INV-5", Customer: "C",
		Amount: &amount, RaisedOn: on(3),
	}, at(3, 9))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Actor != "Ramesh" {
		t.Errorf("the actor was stored as %q rather than the roster's %q", entry.Actor, "Ramesh")
	}
}

// TestAnUnknownMethodIsRefused: a select element whose placeholder option has
// no explicit value submits its own label text. It must not become a method.
func TestAnUnknownMethodIsRefused(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-6", "C", "100.00", 3)
	amount, _ := ParseAmount("100.00", INR)
	for _, method := range []Method{"", "— pick one —", "CASH ", "gcash", "Cash on delivery"} {
		_, err := ledger.Append(Entry{
			Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-6", Amount: &amount,
			Method: method, CollectedOn: on(3), Evidence: "x",
		}, at(3, 17))
		if method == "CASH " {
			// Only because it trims and lower-cases to a real method.
			if err != nil {
				t.Errorf("%q should normalise to cash: %v", method, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("the method %q was accepted", method)
		}
	}
}

func TestADigitalCollectionNeedsAReferenceAndCashDoesNot(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-7", "C", "600.00", 3)
	amount, _ := ParseAmount("300.00", INR)

	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-7", Amount: &amount,
		Method: MethodUPI, CollectedOn: on(3),
	}, at(3, 17)); err == nil {
		t.Error("a UPI collection with no reference number was accepted")
	}
	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-7", Amount: &amount,
		Method: MethodCash, CollectedOn: on(3),
	}, at(3, 17)); err != nil {
		t.Errorf("a cash collection with no reference was refused: %v", err)
	}
}

func TestADuplicateInvoiceReferenceIsRefused(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-8", "C", "100.00", 3)
	amount, _ := ParseAmount("200.00", INR)
	if _, err := ledger.Append(Entry{
		Kind: KindInvoice, Actor: "Priya (owner)", Invoice: "inv-8", Customer: "C2",
		Amount: &amount, RaisedOn: on(3),
	}, at(3, 9)); err == nil {
		t.Error("a second invoice with the same reference was accepted; the dues would be ambiguous")
	}
}

func TestACollectionNeedsAnInvoiceToBeAgainst(t *testing.T) {
	ledger := testLedger(t)
	amount, _ := ParseAmount("100.00", INR)
	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "NOT-THERE", Amount: &amount,
		Method: MethodCash, CollectedOn: on(3),
	}, at(3, 17)); err == nil {
		t.Error("a collection against an invoice nobody raised was accepted")
	}
}

// TestOnlyAnOwnerDoesTheOwnerThings: the role rules are a guard rail with a
// record attached, and they have to actually hold.
func TestOnlyAnOwnerDoesTheOwnerThings(t *testing.T) {
	ledger := testLedger(t)
	first := invoice(t, ledger, "INV-9", "C", "100.00", 3)
	paid := collection(t, ledger, "INV-9", "Ramesh", "100.00", MethodCash, 3, "")

	// A technician changing where the money goes.
	if err := ledger.SetUPIPayee(UPIPayee{VPA: "ramesh.personal@okaxis", Name: "Ramesh"}, "Ramesh", at(4, 9)); err == nil {
		t.Error("a technician changed the firm's UPI address")
	}
	if ledger.Firm.UPI.VPA != "acmefield.pay@hdfcbank" {
		t.Errorf("the firm's address is now %q", ledger.Firm.UPI.VPA)
	}

	// A technician signing off their own collection.
	if _, err := ledger.Append(Entry{
		Kind: KindReconciliation, Actor: "Ramesh", Confirms: paid.Seq, Source: "I counted it",
	}, at(4, 9)); err == nil {
		t.Error("a technician reconciled a collection")
	}

	// A technician voiding an invoice.
	if _, err := ledger.Append(Entry{
		Kind: KindVoid, Actor: "Ramesh", Invoice: first.Invoice, Reason: "mistake",
	}, at(4, 9)); err == nil {
		t.Error("a technician voided an invoice")
	}
}

// TestChangingThePayeeLeavesARowBehind: the swap a technician would want to
// make is visible even when an owner makes it.
func TestChangingThePayeeLeavesARowBehind(t *testing.T) {
	ledger := testLedger(t)
	before := len(ledger.Entries)
	if err := ledger.SetUPIPayee(UPIPayee{VPA: "newaccount.pay@icici", Name: "ACME FIELD SERVICES"}, "Priya (owner)", at(9, 9)); err != nil {
		t.Fatal(err)
	}
	if len(ledger.Entries) != before+1 {
		t.Fatal("changing the payee appended no row")
	}
	row := ledger.Entries[len(ledger.Entries)-1]
	if row.Kind != KindPayeeChange {
		t.Fatalf("the row is a %s", row.Kind)
	}
	if row.Was != "acmefield.pay@hdfcbank" || row.Now != "newaccount.pay@icici" {
		t.Errorf("the row says %q became %q", row.Was, row.Now)
	}
	if row.Actor != "Priya (owner)" {
		t.Errorf("the row names %q", row.Actor)
	}
	// A changed address has not been shown to work.
	if ledger.Firm.UPIProven.Proven {
		t.Error("the proof stamp survived a payee change")
	}
}

func TestCorrectionsCannotBeStacked(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-10", "C", "100.00", 3)
	paid := collection(t, ledger, "INV-10", "Ramesh", "100.00", MethodCash, 3, "")

	if _, err := ledger.Append(Entry{Kind: KindReversal, Actor: "Priya (owner)", Supersedes: paid.Seq, Reason: "wrong invoice"}, at(4, 9)); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Append(Entry{Kind: KindReversal, Actor: "Priya (owner)", Supersedes: paid.Seq, Reason: "again"}, at(4, 10)); err == nil {
		t.Error("the same collection was reversed twice")
	}
	if _, err := ledger.Append(Entry{Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: paid.Seq, Source: "statement"}, at(4, 11)); err == nil {
		t.Error("a reversed collection was reconciled")
	}
	if _, err := ledger.Append(Entry{Kind: KindReversal, Actor: "Priya (owner)", Supersedes: 1, Reason: "x"}, at(4, 12)); err == nil {
		t.Error("an invoice row was reversed as though it were a collection")
	}
	if _, err := ledger.Append(Entry{Kind: KindReversal, Actor: "Priya (owner)", Supersedes: 999, Reason: "x"}, at(4, 12)); err == nil {
		t.Error("a row that does not exist was reversed")
	}
	if _, err := ledger.Append(Entry{Kind: KindReversal, Actor: "Priya (owner)", Supersedes: paid.Seq}, at(4, 13)); err == nil {
		t.Error("a reversal with no reason was accepted")
	}
}

func TestAReconciliationNeedsItsSource(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-11", "C", "100.00", 3)
	paid := collection(t, ledger, "INV-11", "Ramesh", "100.00", MethodUPI, 3, "UPI-99887766")

	if _, err := ledger.Append(Entry{Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: paid.Seq}, at(4, 9)); err == nil {
		t.Error("a reconciliation with no source was accepted")
	}
	row, err := ledger.Append(Entry{Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: paid.Seq, Source: "HDFC statement, 4 Dec"}, at(4, 9))
	if err != nil {
		t.Fatal(err)
	}
	if row.Invoice != "INV-11" {
		t.Errorf("the reconciliation row does not carry the invoice: %q", row.Invoice)
	}
	if _, err := ledger.Append(Entry{Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: paid.Seq, Source: "again"}, at(5, 9)); err == nil {
		t.Error("the same collection was reconciled twice")
	}
}

func TestVoidingNeedsTheMoneyDealtWithFirst(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-12", "C", "100.00", 3)
	paid := collection(t, ledger, "INV-12", "Ramesh", "100.00", MethodCash, 3, "")

	if _, err := ledger.Append(Entry{Kind: KindVoid, Actor: "Priya (owner)", Invoice: "INV-12", Reason: "raised twice"}, at(4, 9)); err == nil {
		t.Error("an invoice with a live collection against it was voided, which would make the money vanish")
	}
	if _, err := ledger.Append(Entry{Kind: KindReversal, Actor: "Priya (owner)", Supersedes: paid.Seq, Reason: "wrong invoice"}, at(4, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Append(Entry{Kind: KindVoid, Actor: "Priya (owner)", Invoice: "INV-12", Reason: "raised twice"}, at(4, 11)); err != nil {
		t.Errorf("an invoice with no live collection could not be voided: %v", err)
	}
	// A voided invoice takes no more collections.
	amount, _ := ParseAmount("100.00", INR)
	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "INV-12", Amount: &amount,
		Method: MethodCash, CollectedOn: on(5),
	}, at(5, 9)); err == nil {
		t.Error("money was collected against a voided invoice")
	}
}

func TestTheFirmsCurrencyIsEnforced(t *testing.T) {
	ledger := testLedger(t)
	pesos, _ := ParseAmount("100.00", PHP)
	if _, err := ledger.Append(Entry{
		Kind: KindInvoice, Actor: "Priya (owner)", Invoice: "INV-13", Customer: "C",
		Amount: &pesos, RaisedOn: on(3),
	}, at(3, 9)); err == nil {
		t.Error("a peso invoice was raised by a rupee firm")
	}
}

func TestNormaliseRenumbersAHandEditedFile(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "INV-14", "C", "100.00", 3)
	// Somebody has edited the file and given two rows the same number.
	for i := range ledger.Entries {
		ledger.Entries[i].Seq = 1
	}
	ledger.Normalise()
	for i, entry := range ledger.Entries {
		if entry.Seq != i+1 {
			t.Fatalf("row %d is numbered %d after normalising", i+1, entry.Seq)
		}
	}
}

func TestQRPHSettingsArePricedBeforeTheyAreStored(t *testing.T) {
	ledger := testLedger(t)
	ledger.Firm.Currency = PHP
	// A template number outside the permitted range must be refused at the
	// form, not discovered at a doorstep.
	if err := ledger.SetQRPHPayee(QRPHPayee{
		AccountTemplate: "99", MerchantName: "ACME", MerchantCity: "QC",
		AccountObjects: []QRPHObject{{ID: "00", Value: "ph.ppmi.p2m"}},
	}, "Priya (owner)", at(3, 9)); err == nil {
		t.Error("a merchant account template outside the range was stored")
	}
	if err := ledger.SetQRPHPayee(QRPHPayee{
		AccountTemplate: "28", MerchantName: "ACME FIELD", MerchantCity: "QUEZON CITY",
		AccountObjects: []QRPHObject{{ID: "00", Value: "ph.ppmi.p2m"}, {ID: "01", Value: "123456789012"}},
	}, "Priya (owner)", at(3, 10)); err != nil {
		t.Fatalf("a workable merchant identity was refused: %v", err)
	}
	if !ledger.Firm.HasQRPHPayee() {
		t.Error("the merchant identity was not stored")
	}
	last := ledger.Entries[len(ledger.Entries)-1]
	if last.Kind != KindPayeeChange || !strings.Contains(last.Now, "ACME FIELD") {
		t.Errorf("the change was not recorded: %+v", last)
	}
}
