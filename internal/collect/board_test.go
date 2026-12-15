package collect

import (
	"strings"
	"testing"
)

func rowFor(t *testing.T, board Board, actor string) BoardRow {
	t.Helper()
	for _, row := range board.Rows {
		if row.Actor == actor {
			return row
		}
	}
	t.Fatalf("%s is not on the board for %s", actor, board.On)
	return BoardRow{}
}

// TestTheBoardSplitsCashFromDigitalPerTechnician is what an owner looks at.
func TestTheBoardSplitsCashFromDigitalPerTechnician(t *testing.T) {
	ledger := testLedger(t)
	for _, reference := range []string{"A", "B", "C", "D", "E"} {
		invoice(t, ledger, reference, "Customer "+reference, "1000.00", 10)
	}
	collection(t, ledger, "A", "Ramesh", "1000.00", MethodCash, 10, "receipt 441")
	collection(t, ledger, "B", "Ramesh", "1000.00", MethodCash, 10, "receipt 442")
	collection(t, ledger, "C", "Ramesh", "1000.00", MethodUPI, 10, "UPI-11223344")
	collection(t, ledger, "D", "Suresh", "1000.00", MethodUPI, 10, "UPI-55667788")
	collection(t, ledger, "E", "Suresh", "1000.00", MethodBankTransfer, 10, "NEFT-9900")

	board := ledger.BoardOn(on(10))
	if len(board.Rows) != 2 {
		t.Fatalf("%d people are on the board, want 2", len(board.Rows))
	}

	ramesh := rowFor(t, board, "Ramesh")
	if ramesh.Cash.Minor != 200000 || ramesh.Digital.Minor != 100000 || ramesh.Total.Minor != 300000 {
		t.Errorf("Ramesh: cash %s, digital %s, total %s", ramesh.Cash, ramesh.Digital, ramesh.Total)
	}
	if ramesh.CashCount != 2 || ramesh.DigitalCount != 1 {
		t.Errorf("Ramesh: %d cash and %d digital collections", ramesh.CashCount, ramesh.DigitalCount)
	}
	if ramesh.CashShare != 66 {
		t.Errorf("Ramesh's cash share is %d%%, want 66", ramesh.CashShare)
	}

	suresh := rowFor(t, board, "Suresh")
	if !suresh.Cash.IsZero() || suresh.Digital.Minor != 200000 {
		t.Errorf("Suresh: cash %s, digital %s", suresh.Cash, suresh.Digital)
	}

	if board.Totals.Total.Minor != 500000 || board.Totals.Cash.Minor != 200000 {
		t.Errorf("the firm total is %s of which %s cash", board.Totals.Total, board.Totals.Cash)
	}
	if !strings.Contains(board.Says, "Marked paid, by the people named") ||
		!strings.Contains(board.Says, "Not confirmed received") {
		t.Errorf("the board does not say what it is: %s", board.Says)
	}
}

// TestTheBoardTotalIsDerivedByReplaying: there is no stored running total, so
// the same entries always produce the same figures and a new row changes them.
func TestTheBoardTotalIsDerivedByReplaying(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "R1", "C", "1000.00", 10)
	invoice(t, ledger, "R2", "C", "1000.00", 10)
	collection(t, ledger, "R1", "Ramesh", "1000.00", MethodCash, 10, "")

	first := ledger.BoardOn(on(10))
	again := ledger.BoardOn(on(10))
	if first.Totals.Total != again.Totals.Total {
		t.Fatal("two reads of the same register gave different totals")
	}
	if first.Totals.Total.Minor != 100000 {
		t.Fatalf("the total is %s", first.Totals.Total)
	}

	collection(t, ledger, "R2", "Suresh", "250.00", MethodUPI, 10, "UPI-1")
	after := ledger.BoardOn(on(10))
	if after.Totals.Total.Minor != 125000 {
		t.Errorf("after a second collection the total is %s, want ₹1,250.00", after.Totals.Total)
	}

	// The sum of the rows must equal the total, which is what "replayed" means.
	sum := Zero(INR)
	for _, row := range after.Rows {
		sum, _ = sum.Add(row.Total)
	}
	if sum != after.Totals.Total {
		t.Errorf("the rows add up to %s but the total says %s", sum, after.Totals.Total)
	}
}

// TestAReversedCollectionIsOffTheTotalAndStillOnTheBoard.
func TestAReversedCollectionIsOffTheTotalAndStillOnTheBoard(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "V1", "C", "1000.00", 10)
	invoice(t, ledger, "V2", "C", "1000.00", 10)
	collection(t, ledger, "V1", "Ramesh", "1000.00", MethodCash, 10, "")
	bad := collection(t, ledger, "V2", "Ramesh", "1000.00", MethodCash, 10, "")
	if _, err := ledger.Append(Entry{
		Kind: KindReversal, Actor: "Priya (owner)", Supersedes: bad.Seq, Reason: "entered twice",
	}, at(11, 9)); err != nil {
		t.Fatal(err)
	}

	board := ledger.BoardOn(on(10))
	ramesh := rowFor(t, board, "Ramesh")
	if ramesh.Total.Minor != 100000 {
		t.Errorf("the reversed collection is still in the total: %s", ramesh.Total)
	}
	if ramesh.Reversed.Minor != 100000 || ramesh.ReversedCount != 1 {
		t.Errorf("the reversal is not shown: %s across %d", ramesh.Reversed, ramesh.ReversedCount)
	}
	if len(ramesh.Reversals) != 1 {
		t.Error("the reversed collection is not listed on the row")
	}
}

// TestAnEmptyBoardIsNotASilentOne: no collections recorded for a day must read
// as nothing written down, not as nothing collected.
func TestAnEmptyBoardIsNotASilentOne(t *testing.T) {
	ledger := testLedger(t)
	board := ledger.BoardOn(on(10))
	if len(board.Rows) != 0 {
		t.Fatal("an empty register produced board rows")
	}
	for _, phrase := range []string{"does not mean nothing was collected", "nothing has been written down"} {
		if !strings.Contains(board.Says, phrase) {
			t.Errorf("the empty board does not say %q: %s", phrase, board.Says)
		}
	}
}

// TestTheBoardGroupsByTheDayTheMoneyChangedHands, not by the day the row was
// typed. A Saturday collection entered on Monday belongs to Saturday.
func TestTheBoardGroupsByTheDayTheMoneyChangedHands(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "LATE-ENTRY", "C", "700.00", 5)
	amount, _ := ParseAmount("700.00", INR)
	if _, err := ledger.Append(Entry{
		Kind: KindCollection, Actor: "Ramesh", Invoice: "LATE-ENTRY", Amount: &amount,
		Method: MethodCash, CollectedOn: on(5),
	}, at(8, 10)); err != nil { // typed three days later
		t.Fatal(err)
	}

	if saturday := ledger.BoardOn(on(5)); saturday.Totals.Total.Minor != 70000 {
		t.Errorf("the collection is not on the day it changed hands: %s", saturday.Totals.Total)
	}
	if monday := ledger.BoardOn(on(8)); !monday.Totals.Total.IsZero() {
		t.Errorf("the collection landed on the day it was typed: %s", monday.Totals.Total)
	}
	// The row still shows when it was typed, so a late entry is visible.
	row := rowFor(t, ledger.BoardOn(on(5)), "Ramesh")
	if row.Collections[0].RecordedAt.Day() != 8 {
		t.Errorf("the recording time is not carried: %s", row.Collections[0].RecordedAt)
	}
}

func TestEveryBoardFigureSaysWhereItCameFrom(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "D1", "C", "500.00", 10)
	paid := collection(t, ledger, "D1", "Ramesh", "500.00", MethodCash, 10, "")

	board := ledger.BoardOn(on(10))
	row := rowFor(t, board, "Ramesh")
	found := false
	for _, seq := range row.DerivedFrom.Rows {
		if seq == paid.Seq {
			found = true
		}
	}
	if !found {
		t.Errorf("the row's derivation %v does not name register row %d", row.DerivedFrom.Rows, paid.Seq)
	}
	for _, phrase := range []string{"cash", "digital", "reconciled against a named source", "Replayed from row"} {
		if !strings.Contains(row.DerivedFrom.Says, phrase) {
			t.Errorf("the derivation does not mention %q: %s", phrase, row.DerivedFrom.Says)
		}
	}
	if !strings.Contains(board.DerivedFrom.Says, "No total on it is stored anywhere") {
		t.Errorf("the board does not say its totals are not stored: %s", board.DerivedFrom.Says)
	}
}

func TestReconciledAndUnreconciledSplitOnTheBoard(t *testing.T) {
	ledger := testLedger(t)
	invoice(t, ledger, "S1", "C", "400.00", 10)
	invoice(t, ledger, "S2", "C", "600.00", 10)
	first := collection(t, ledger, "S1", "Ramesh", "400.00", MethodUPI, 10, "UPI-1")
	collection(t, ledger, "S2", "Ramesh", "600.00", MethodCash, 10, "")
	if _, err := ledger.Append(Entry{
		Kind: KindReconciliation, Actor: "Priya (owner)", Confirms: first.Seq, Source: "HDFC statement",
	}, at(11, 9)); err != nil {
		t.Fatal(err)
	}
	row := rowFor(t, ledger.BoardOn(on(10)), "Ramesh")
	if row.Reconciled.Minor != 40000 || row.Unreconciled.Minor != 60000 {
		t.Errorf("reconciled %s, unreconciled %s", row.Reconciled, row.Unreconciled)
	}
}

// TestSpreadSumsTheDailyBoards and names whoever is nearly all cash.
func TestSpreadSumsTheDailyBoards(t *testing.T) {
	ledger := testLedger(t)
	for day := 10; day <= 12; day++ {
		for _, who := range []string{"Ramesh", "Suresh"} {
			reference := who + "-" + string(rune('0'+day-10))
			invoice(t, ledger, reference, "C", "1000.00", day)
			method := MethodCash
			if who == "Suresh" {
				method = MethodUPI
			}
			evidence := ""
			if method == MethodUPI {
				evidence = "UPI-" + reference
			}
			collection(t, ledger, reference, who, "1000.00", method, day, evidence)
		}
	}

	spread := ledger.SpreadOver(on(10), on(12))
	if spread.Totals.Total.Minor != 600000 {
		t.Errorf("three days of two thousand rupees came to %s", spread.Totals.Total)
	}
	ramesh := rowFor(t, Board{On: spread.From, Rows: spread.Rows}, "Ramesh")
	if ramesh.Cash.Minor != 300000 || ramesh.CashShare != 100 {
		t.Errorf("Ramesh: %s cash, %d%% share", ramesh.Cash, ramesh.CashShare)
	}
	if !strings.Contains(spread.Says, "Mostly cash: Ramesh (100% cash)") {
		t.Errorf("the pattern is not named: %s", spread.Says)
	}
	if !strings.Contains(spread.Says, "a pattern, not a finding") {
		t.Errorf("the pattern is stated as a finding: %s", spread.Says)
	}

	// A window with nothing in it says so.
	quiet := ledger.SpreadOver(on(20), on(22))
	if !strings.Contains(quiet.Says, "a silent register, not a quiet fortnight") {
		t.Errorf("an empty window does not say so: %s", quiet.Says)
	}
	// A backwards window is refused rather than silently producing nothing.
	backwards := ledger.SpreadOver(on(12), on(10))
	if !strings.Contains(backwards.Says, "before it starts") {
		t.Errorf("a backwards window does not say so: %s", backwards.Says)
	}
}

func TestDaysWithCollectionsAreNewestFirst(t *testing.T) {
	ledger := testLedger(t)
	for _, day := range []int{10, 14, 12} {
		reference := "X" + string(rune('0'+day-10))
		invoice(t, ledger, reference, "C", "100.00", day)
		collection(t, ledger, reference, "Ramesh", "100.00", MethodCash, day, "")
	}
	days := ledger.DaysWithCollections()
	if len(days) != 3 {
		t.Fatalf("%d days have collections", len(days))
	}
	if days[0].Day != 14 || days[1].Day != 12 || days[2].Day != 10 {
		t.Errorf("the days came back as %s, %s, %s", days[0], days[1], days[2])
	}
}
