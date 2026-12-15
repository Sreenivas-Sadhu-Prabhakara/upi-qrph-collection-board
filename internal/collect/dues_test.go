package collect

import (
	"strings"
	"testing"
)

func stateOf(t *testing.T, ledger *Ledger, reference string, asOf Date) InvoiceState {
	t.Helper()
	for _, state := range ledger.Invoices(asOf) {
		if state.Invoice == reference {
			return state
		}
	}
	t.Fatalf("invoice %s is not on the register", reference)
	return InvoiceState{}
}

// TestThereAreMoreThanTwoStates is the trap this tool was most likely to fall
// into: treating "not marked paid" as "the customer has not paid". The states
// are distinct and the wording of each says what it does and does not mean.
func TestThereAreMoreThanTwoStates(t *testing.T) {
	ledger := testLedger(t)

	invoice(t, ledger, "NOTHING", "Mrs Nair", "1200.00", 3)

	invoice(t, ledger, "PART", "Mr Dizon", "1000.00", 3)
	collection(t, ledger, "PART", "Ramesh", "400.00", MethodCash, 3, "")

	invoice(t, ledger, "ATTESTED", "Mrs Rao", "800.00", 3)
	collection(t, ledger, "ATTESTED", "Ramesh", "800.00", MethodCash, 3, "")

	invoice(t, ledger, "CHECKED", "Mr Cruz", "500.00", 3)
	checked := collection(t, ledger, "CHECKED", "Suresh", "500.00", MethodUPI, 3, "UPI-123456")
	if _, err := ledger.Append(Entry{
		Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: checked.Seq,
		Source: "HDFC current account statement, 4 December",
	}, at(4, 9)); err != nil {
		t.Fatal(err)
	}

	asOf := on(5)
	cases := []struct {
		reference  string
		want       Settlement
		mustSay    []string
		mustNotSay []string
	}{
		{"NOTHING", SettlementNotRecorded,
			[]string{"NOT the same as the customer not having paid", "nobody wrote it down"},
			[]string{"unpaid"}},
		{"PART", SettlementPartRecorded,
			[]string{"₹400.00 of ₹1,000.00", "may be unpaid or may be uncollected paperwork"}, nil},
		{"ATTESTED", SettlementMarkedPaid,
			[]string{"marked paid by Ramesh", "audit trail and not a receipt"},
			[]string{"confirmed"}},
		{"CHECKED", SettlementReconciled,
			[]string{"reconciled against a named source", "Still an attestation"}, nil},
	}
	for _, c := range cases {
		state := stateOf(t, ledger, c.reference, asOf)
		if state.Settlement != c.want {
			t.Errorf("%s is %q, want %q", c.reference, state.Settlement, c.want)
		}
		for _, phrase := range c.mustSay {
			if !strings.Contains(state.Says, phrase) {
				t.Errorf("%s does not say %q: %s", c.reference, phrase, state.Says)
			}
		}
		for _, phrase := range c.mustNotSay {
			if strings.Contains(strings.ToLower(state.Says), phrase) {
				t.Errorf("%s says %q, which this tool cannot know: %s", c.reference, phrase, state.Says)
			}
		}
	}
}

// TestNoStateEverReadsAsPaymentConfirmed: every label and sentence the
// interface can print must avoid claiming the money arrived.
func TestNoStateEverReadsAsPaymentConfirmed(t *testing.T) {
	for _, settlement := range []Settlement{
		SettlementNotRecorded, SettlementPartRecorded, SettlementMarkedPaid,
		SettlementReconciled, SettlementOverRecorded, SettlementVoided,
	} {
		label := strings.ToLower(settlement.Label())
		for _, forbidden := range []string{"payment confirmed", "confirmed", "verified", "received"} {
			if strings.Contains(label, forbidden) {
				t.Errorf("the label for %s reads %q, which claims more than this tool knows", settlement, settlement.Label())
			}
		}
	}
	// Nothing is green on one person's word.
	if SettlementMarkedPaid.Colour() == "green" {
		t.Error("an unreconciled attestation is painted green")
	}
}

// TestOverRecordingIsLoud: recording more than was invoiced is an error, and it
// must not be quietly clamped into looking like a settled invoice.
func TestOverRecordingIsLoud(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "OVER", "Mrs Nair", "500.00", 3)
	collection(t, ledger, "OVER", "Ramesh", "500.00", MethodCash, 3, "")
	collection(t, ledger, "OVER", "Suresh", "500.00", MethodCash, 3, "")

	state := stateOf(t, ledger, "OVER", on(5))
	if state.Settlement != SettlementOverRecorded {
		t.Fatalf("two full collections against one invoice came out as %q", state.Settlement)
	}
	if state.Settlement.Colour() != "red" {
		t.Error("an over-recorded invoice is not painted red")
	}
	if !strings.Contains(state.Says, "Something is wrong") {
		t.Errorf("the sentence does not say something is wrong: %s", state.Says)
	}
	if state.Outstanding.Minor != -50000 {
		t.Errorf("the outstanding figure is %s; it should show the overshoot rather than nought", state.Outstanding)
	}
	// It has to stay in the pending list, where somebody will see it.
	found := false
	for _, pending := range ledger.PendingDues(on(5)) {
		if pending.Invoice == "OVER" {
			found = true
			if pending.Row == 0 {
				t.Error("the pending row has no register row")
			}
		}
	}
	if !found {
		t.Error("an over-recorded invoice disappeared from the pending dues")
	}
}

// TestAReversalRemovesMoneyFromTheTotalsButNotFromTheRegister.
func TestAReversalRemovesMoneyFromTheTotalsButNotFromTheRegister(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "REV", "Mr Dizon", "900.00", 3)
	paid := collection(t, ledger, "REV", "Ramesh", "900.00", MethodCash, 3, "")
	if _, err := ledger.Append(Entry{
		Kind: KindReversal, Actor: "Priya (owner)", Supersedes: paid.Seq,
		Reason: "the cash never reached the office",
	}, at(4, 9)); err != nil {
		t.Fatal(err)
	}

	state := stateOf(t, ledger, "REV", on(5))
	if state.Settlement != SettlementNotRecorded {
		t.Errorf("after the only collection was reversed the invoice is %q", state.Settlement)
	}
	if !state.Collected.IsZero() {
		t.Errorf("the reversed collection is still counted: %s", state.Collected)
	}
	if len(state.Reversals) != 1 {
		t.Fatalf("the reversed collection is not shown: %d reversals", len(state.Reversals))
	}
	if state.Reversals[0].ReversedReason != "the cash never reached the office" {
		t.Errorf("the reason is not carried: %q", state.Reversals[0].ReversedReason)
	}
	if !strings.Contains(state.Reversals[0].Says, "Marked paid by Ramesh") {
		t.Errorf("the reversed row no longer names who recorded it: %s", state.Reversals[0].Says)
	}
}

// TestEveryFigureSaysWhereItCameFrom.
func TestEveryFigureSaysWhereItCameFrom(t *testing.T) {
	ledger := testLedger(t)
	raised := invoice(t, ledger, "TRACE", "Mrs Rao", "1000.00", 3)
	first := collection(t, ledger, "TRACE", "Ramesh", "400.00", MethodCash, 3, "")
	second := collection(t, ledger, "TRACE", "Suresh", "600.00", MethodUPI, 4, "UPI-55443322")

	state := stateOf(t, ledger, "TRACE", on(5))
	want := map[int]bool{raised.Seq: true, first.Seq: true, second.Seq: true}
	for _, row := range state.DerivedFrom.Rows {
		delete(want, row)
	}
	if len(want) != 0 {
		t.Errorf("the derivation does not name every row behind the figure: %v missing from %v", want, state.DerivedFrom.Rows)
	}
	for _, phrase := range []string{"₹1,000.00 invoiced", "replayed from register row", "Nothing on this line is stored"} {
		if !strings.Contains(state.DerivedFrom.Says, phrase) {
			t.Errorf("the derivation does not say %q: %s", phrase, state.DerivedFrom.Says)
		}
	}
}

// TestOverdueNeedsADueDate: an invoice with no due date is never overdue,
// because the tool was not given a date to judge it against.
func TestOverdueNeedsADueDate(t *testing.T) {
	ledger := testLedger(t)
	amount, _ := ParseAmount("100.00", INR)
	if _, err := ledger.Append(Entry{
		Kind: KindInvoice, Actor: "Priya (owner)", Invoice: "NODUE", Customer: "C",
		Amount: &amount, RaisedOn: on(1),
	}, at(1, 9)); err != nil {
		t.Fatal(err)
	}
	invoice(t, ledger, "WITHDUE", "C", "100.00", 1) // due on the 8th

	late := stateOf(t, ledger, "WITHDUE", on(20))
	if !late.Overdue || late.DaysOverdue != 12 {
		t.Errorf("an invoice due on the 8th, read on the 20th, is overdue=%v by %d days", late.Overdue, late.DaysOverdue)
	}
	open := stateOf(t, ledger, "NODUE", on(20))
	if open.Overdue {
		t.Error("an invoice with no due date was called overdue")
	}

	// An invoice whose money has been recorded is not overdue, whatever the
	// date.
	collection(t, ledger, "WITHDUE", "Ramesh", "100.00", MethodCash, 2, "")
	settled := stateOf(t, ledger, "WITHDUE", on(20))
	if settled.Overdue {
		t.Error("an invoice with its full amount recorded was called overdue")
	}
}

// TestAnEmptyPendingListIsNeverAllClear is the most dangerous bug class in this
// catalogue. A pending list with nothing in it must not read as everybody
// having paid.
func TestAnEmptyPendingListIsNeverAllClear(t *testing.T) {
	empty := testLedger(t)
	summary := empty.SummariseDues(on(5))
	if len(empty.PendingDues(on(5))) != 0 {
		t.Fatal("the empty ledger has pending dues")
	}
	if !strings.Contains(summary.Says, "empty register") {
		t.Errorf("an empty register does not say so: %s", summary.Says)
	}

	ledger := testLedger(t)
	invoice(t, ledger, "DONE", "C", "100.00", 3)
	collection(t, ledger, "DONE", "Ramesh", "100.00", MethodCash, 3, "")
	summary = ledger.SummariseDues(on(5))
	if len(ledger.PendingDues(on(5))) != 0 {
		t.Fatal("a fully attested invoice is still pending")
	}
	for _, phrase := range []string{"what has been RECORDED", "not confirmation that the money arrived"} {
		if !strings.Contains(summary.Says, phrase) {
			t.Errorf("the summary does not say %q: %s", phrase, summary.Says)
		}
	}
	if summary.MarkedPaid != 1 || summary.Reconciled != 0 {
		t.Errorf("the summary counts marked paid=%d reconciled=%d", summary.MarkedPaid, summary.Reconciled)
	}
}

func TestPendingDuesPutsTheWorstFirst(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "QUIET", "C", "100.00", 18) // due on the 25th, not yet late
	invoice(t, ledger, "LATE", "C", "100.00", 1)   // due on the 8th
	invoice(t, ledger, "BROKEN", "C", "100.00", 3) // over-recorded below
	collection(t, ledger, "BROKEN", "Ramesh", "100.00", MethodCash, 3, "")
	collection(t, ledger, "BROKEN", "Suresh", "100.00", MethodCash, 3, "")

	pending := ledger.PendingDues(on(20))
	if len(pending) != 3 {
		t.Fatalf("%d invoices are pending, want 3", len(pending))
	}
	if pending[0].Invoice != "BROKEN" {
		t.Errorf("the over-recorded invoice is not first: %s", pending[0].Invoice)
	}
	if pending[1].Invoice != "LATE" {
		t.Errorf("the overdue invoice is not second: %s", pending[1].Invoice)
	}
	if pending[2].Invoice != "QUIET" {
		t.Errorf("the invoice that is not yet due is not last: %s", pending[2].Invoice)
	}
}

func TestVoidedInvoicesLeaveTheDuesAndKeepTheirRow(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "GONE", "C", "100.00", 3)
	if _, err := ledger.Append(Entry{
		Kind: KindVoid, Actor: "Priya (owner)", Invoice: "GONE", Reason: "raised against the wrong customer",
	}, at(4, 9)); err != nil {
		t.Fatal(err)
	}
	state := stateOf(t, ledger, "GONE", on(5))
	if state.Settlement != SettlementVoided {
		t.Errorf("a voided invoice is %q", state.Settlement)
	}
	if !strings.Contains(state.Says, "the row stays on the register") {
		t.Errorf("the sentence does not say the row stays: %s", state.Says)
	}
	for _, pending := range ledger.PendingDues(on(5)) {
		if pending.Invoice == "GONE" {
			t.Error("a voided invoice is still being chased")
		}
	}
	summary := ledger.SummariseDues(on(5))
	if summary.Voided != 1 || !summary.Outstanding.IsZero() {
		t.Errorf("a voided invoice counts as %d voided and %s outstanding", summary.Voided, summary.Outstanding)
	}
}

// TestSelfReconciliationIsVisible: in a one-person firm the owner collects and
// signs off, which is fine and must be visible rather than hidden.
func TestSelfReconciliationIsVisible(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "SELF", "C", "100.00", 3)
	paid := collection(t, ledger, "SELF", "Priya (owner)", "100.00", MethodCash, 3, "")
	if _, err := ledger.Append(Entry{
		Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: paid.Seq, Source: "cash box count",
	}, at(4, 9)); err != nil {
		t.Fatal(err)
	}
	state := stateOf(t, ledger, "SELF", on(5))
	if len(state.Collections) != 1 || !state.Collections[0].SelfReconciled {
		t.Error("the owner signing off their own collection is not marked as such")
	}
}
