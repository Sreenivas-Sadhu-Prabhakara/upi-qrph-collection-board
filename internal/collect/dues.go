package collect

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Settlement is what this tool knows about an invoice. There are deliberately
// more than two states, because "not marked paid" and "the customer has not
// paid" are different facts and reading one as the other is how a field firm
// chases a customer who settled up three weeks ago.
type Settlement string

const (
	// SettlementNotRecorded means nobody has recorded anything against this
	// invoice. It does NOT mean the customer has not paid. It means this tool
	// has been told nothing, which is a different thing and is labelled as one
	// everywhere it appears.
	SettlementNotRecorded Settlement = "not-recorded"
	// SettlementPartRecorded means some money has been attested, and the
	// invoice is not covered.
	SettlementPartRecorded Settlement = "part-recorded"
	// SettlementMarkedPaid means the whole amount has been attested by
	// somebody, and nobody has yet checked it against a bank statement or a
	// cash count. This is the state most doorstep collections sit in. It is an
	// audit trail, not a receipt.
	SettlementMarkedPaid Settlement = "marked-paid"
	// SettlementReconciled means every collection against the invoice has been
	// confirmed by an owner against a named source. Still an attestation — by
	// a second person, against something they say they saw.
	SettlementReconciled Settlement = "reconciled"
	// SettlementOverRecorded means more has been recorded than was invoiced.
	// Something is wrong: a double entry, the wrong invoice, or an amount
	// mistyped. It is shown loudly rather than quietly clamped to the invoice
	// amount, because a clamp would make a mistake look like a settled bill.
	SettlementOverRecorded Settlement = "over-recorded"
	// SettlementVoided means the invoice was cancelled.
	SettlementVoided Settlement = "voided"
)

// Colour is the traffic light the interface paints the state. Nothing is green
// on an attestation alone.
func (s Settlement) Colour() string {
	switch s {
	case SettlementReconciled:
		return "green"
	case SettlementMarkedPaid:
		return "amber"
	case SettlementPartRecorded:
		return "amber"
	case SettlementOverRecorded:
		return "red"
	case SettlementVoided:
		return "grey"
	}
	return "grey"
}

// Label is the short form on a chip. None of them says "paid" on its own.
func (s Settlement) Label() string {
	switch s {
	case SettlementNotRecorded:
		return "nothing recorded"
	case SettlementPartRecorded:
		return "part recorded"
	case SettlementMarkedPaid:
		return "marked paid, unreconciled"
	case SettlementReconciled:
		return "reconciled"
	case SettlementOverRecorded:
		return "over-recorded"
	case SettlementVoided:
		return "voided"
	}
	return string(s)
}

// Derivation is where a figure came from: the rows of the register that were
// replayed to produce it, and a sentence saying how. Every total this tool
// shows carries one, because a number on a collection board that cannot be
// traced back to the rows behind it is a number nobody can argue with.
type Derivation struct {
	Rows []int  `json:"rows"`
	Says string `json:"says"`
}

// CollectionView is one collection as the interface shows it, with everything
// needed to say who attested what and whether anybody has checked it.
type CollectionView struct {
	Row         int       `json:"row"`
	Invoice     string    `json:"invoice"`
	Customer    string    `json:"customer"`
	Actor       string    `json:"actor"`
	Method      Method    `json:"method"`
	MethodLabel string    `json:"methodLabel"`
	Bucket      Bucket    `json:"bucket"`
	Amount      Amount    `json:"amount"`
	CollectedOn Date      `json:"collectedOn"`
	RecordedAt  time.Time `json:"recordedAt"`
	Evidence    string    `json:"evidence"`

	// Says is the one line the interface prints instead of the word "paid".
	Says string `json:"says"`

	Reversed       bool   `json:"reversed"`
	ReversedByRow  int    `json:"reversedByRow,omitempty"`
	ReversedBy     string `json:"reversedBy,omitempty"`
	ReversedReason string `json:"reversedReason,omitempty"`

	Reconciled       bool   `json:"reconciled"`
	ReconciledByRow  int    `json:"reconciledByRow,omitempty"`
	ReconciledBy     string `json:"reconciledBy,omitempty"`
	ReconciledSource string `json:"reconciledSource,omitempty"`
	// SelfReconciled is true where the person who said they took the money is
	// also the person who signed it off. Legitimate in a one-person firm, worth
	// seeing in any other, so the tool shows it rather than hiding it.
	SelfReconciled bool `json:"selfReconciled"`
}

// InvoiceState is one invoice, derived by replaying the register. Nothing here
// is stored: every figure is recomputed from the rows each time it is asked
// for, so there is no running total to drift out of step with the entries.
type InvoiceState struct {
	Invoice  string `json:"invoice"`
	Customer string `json:"customer"`
	RaisedBy string `json:"raisedBy"`
	Row      int    `json:"row"`
	RaisedOn Date   `json:"raisedOn"`
	DueOn    Date   `json:"dueOn"`
	Amount   Amount `json:"amount"`
	Note     string `json:"note,omitempty"`

	Collected   Amount `json:"collected"`
	Reconciled  Amount `json:"reconciled"`
	Outstanding Amount `json:"outstanding"`

	Settlement Settlement `json:"settlement"`
	// Says is the honest sentence for the state, printed in full wherever the
	// state is shown. The chip label alone is not allowed to carry the meaning.
	Says string `json:"says"`

	Collections []CollectionView `json:"collections"`
	Reversals   []CollectionView `json:"reversals"`

	VoidedByRow  int    `json:"voidedByRow,omitempty"`
	VoidedBy     string `json:"voidedBy,omitempty"`
	VoidedReason string `json:"voidedReason,omitempty"`

	// Overdue is true only when a due date was set and has gone by and the
	// invoice is not covered. An invoice with no due date is never overdue,
	// because the tool was not given a date to judge it against.
	Overdue     bool `json:"overdue"`
	DaysOverdue int  `json:"daysOverdue"`

	DerivedFrom Derivation `json:"derivedFrom"`
}

// Invoices replays the whole register and returns the state of every invoice,
// newest first.
func (l *Ledger) Invoices(asOf Date) []InvoiceState {
	currency := l.Firm.Currency
	states := []InvoiceState{}
	index := map[string]int{}

	for _, entry := range l.Entries {
		if entry.Kind != KindInvoice {
			continue
		}
		amount := Zero(currency)
		if entry.Amount != nil {
			amount = *entry.Amount
		}
		states = append(states, InvoiceState{
			Invoice:     entry.Invoice,
			Customer:    entry.Customer,
			RaisedBy:    entry.Actor,
			Row:         entry.Seq,
			RaisedOn:    entry.RaisedOn,
			DueOn:       entry.DueOn,
			Amount:      amount,
			Note:        entry.Note,
			Collected:   Zero(amount.Currency),
			Reconciled:  Zero(amount.Currency),
			Outstanding: amount,
			Collections: []CollectionView{},
			Reversals:   []CollectionView{},
			DerivedFrom: Derivation{Rows: []int{entry.Seq}},
		})
		index[strings.ToLower(entry.Invoice)] = len(states) - 1
	}

	for _, entry := range l.Entries {
		at, found := index[strings.ToLower(entry.Invoice)]
		if !found {
			continue
		}
		state := &states[at]
		switch entry.Kind {
		case KindVoid:
			state.VoidedByRow = entry.Seq
			state.VoidedBy = entry.Actor
			state.VoidedReason = entry.Reason
			state.DerivedFrom.Rows = append(state.DerivedFrom.Rows, entry.Seq)
		case KindCollection:
			view := l.collectionView(entry)
			state.DerivedFrom.Rows = append(state.DerivedFrom.Rows, entry.Seq)
			if view.ReversedByRow != 0 {
				state.DerivedFrom.Rows = append(state.DerivedFrom.Rows, view.ReversedByRow)
			}
			if view.ReconciledByRow != 0 {
				state.DerivedFrom.Rows = append(state.DerivedFrom.Rows, view.ReconciledByRow)
			}
			if view.Reversed {
				state.Reversals = append(state.Reversals, view)
				break
			}
			state.Collections = append(state.Collections, view)
			if sum, err := state.Collected.Add(view.Amount); err == nil {
				state.Collected = sum
			}
			if view.Reconciled {
				if sum, err := state.Reconciled.Add(view.Amount); err == nil {
					state.Reconciled = sum
				}
			}
		}
	}

	for i := range states {
		settle(&states[i], asOf)
	}
	sort.SliceStable(states, func(i, j int) bool { return states[i].Row > states[j].Row })
	return states
}

// collectionView builds the view of one collection row, including whatever has
// since been appended about it.
func (l *Ledger) collectionView(entry Entry) CollectionView {
	amount := Zero(l.Firm.Currency)
	if entry.Amount != nil {
		amount = *entry.Amount
	}
	view := CollectionView{
		Row:         entry.Seq,
		Invoice:     entry.Invoice,
		Customer:    entry.Customer,
		Actor:       entry.Actor,
		Method:      entry.Method,
		MethodLabel: entry.Method.Label(),
		Bucket:      entry.Method.Bucket(),
		Amount:      amount,
		CollectedOn: entry.CollectedOn,
		RecordedAt:  entry.RecordedAt,
		Evidence:    entry.Evidence,
	}

	reference := view.Evidence
	if reference == "" {
		reference = "no reference given"
	}
	view.Says = fmt.Sprintf("Marked paid by %s — %s %s, said to have changed hands on %s, recorded %s, evidence: %s.",
		view.Actor, view.MethodLabel, view.Amount.Display(), view.CollectedOn,
		view.RecordedAt.Format("2006-01-02 15:04"), reference)

	if row := l.supersededBy(entry.Seq); row != 0 {
		view.Reversed = true
		view.ReversedByRow = row
		if reversal, found := l.EntryAt(row); found {
			view.ReversedBy = reversal.Actor
			view.ReversedReason = reversal.Reason
		}
	}
	if row := l.reconciledBy(entry.Seq); row != 0 {
		view.Reconciled = true
		view.ReconciledByRow = row
		if reconciliation, found := l.EntryAt(row); found {
			view.ReconciledBy = reconciliation.Actor
			view.ReconciledSource = reconciliation.Source
			view.SelfReconciled = strings.EqualFold(reconciliation.Actor, entry.Actor)
		}
	}
	return view
}

// settle decides which of the states an invoice is in and writes the sentence
// that goes with it.
func settle(state *InvoiceState, asOf Date) {
	outstanding, err := state.Amount.Sub(state.Collected)
	if err == nil {
		state.Outstanding = outstanding
	}

	who := attestors(state.Collections)

	switch {
	case state.VoidedByRow != 0:
		state.Settlement = SettlementVoided
		state.Says = fmt.Sprintf("Voided by %s at row %d: %s. It is off the dues and the row stays on the register.",
			state.VoidedBy, state.VoidedByRow, state.VoidedReason)
	case state.Collected.Minor > state.Amount.Minor:
		state.Settlement = SettlementOverRecorded
		state.Says = fmt.Sprintf("More has been recorded against this invoice (%s) than was invoiced (%s). Something is wrong — a double entry, the wrong invoice reference, or a mistyped amount. Find it before you treat anything here as settled.",
			state.Collected.Display(), state.Amount.Display())
	case state.Collected.IsZero():
		state.Settlement = SettlementNotRecorded
		state.Says = "Nothing has been recorded against this invoice. That is NOT the same as the customer not having paid — it may simply mean nobody wrote it down. Ask the technician before you chase the customer."
	case state.Collected.Minor < state.Amount.Minor:
		state.Settlement = SettlementPartRecorded
		state.Says = fmt.Sprintf("%s of %s has been marked paid by %s. %s is unaccounted for, which may be unpaid or may be uncollected paperwork.",
			state.Collected.Display(), state.Amount.Display(), who, state.Outstanding.Display())
	case state.Reconciled.Minor >= state.Amount.Minor:
		state.Settlement = SettlementReconciled
		state.Says = fmt.Sprintf("The whole %s was marked paid by %s and every collection has since been reconciled against a named source by an owner. Still an attestation — by two people now, rather than one.",
			state.Amount.Display(), who)
	default:
		state.Settlement = SettlementMarkedPaid
		state.Says = fmt.Sprintf("The whole %s was marked paid by %s. Nobody has checked it against a bank statement or a cash count, so this tool has an audit trail and not a receipt.",
			state.Amount.Display(), who)
	}

	if !state.DueOn.Zero() && state.DueOn.Before(asOf) &&
		(state.Settlement == SettlementNotRecorded || state.Settlement == SettlementPartRecorded) {
		state.Overdue = true
		state.DaysOverdue = state.DueOn.DaysUntil(asOf)
	}

	rows := uniqueSorted(state.DerivedFrom.Rows)
	state.DerivedFrom = Derivation{
		Rows: rows,
		Says: fmt.Sprintf("%s invoiced, %s marked paid across %d live collection(s), %s reconciled, %s outstanding — replayed from register row(s) %s. Nothing on this line is stored; it is recomputed from the rows each time.",
			state.Amount.Display(), state.Collected.Display(), len(state.Collections),
			state.Reconciled.Display(), state.Outstanding.Display(), rowList(rows)),
	}
}

// attestors names who marked an invoice paid, because "marked paid" with
// nobody's name against it is the thing this tool exists to prevent.
func attestors(views []CollectionView) string {
	seen := map[string]bool{}
	var names []string
	for _, view := range views {
		if !seen[view.Actor] {
			seen[view.Actor] = true
			names = append(names, view.Actor)
		}
	}
	switch len(names) {
	case 0:
		return "nobody"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// PendingDues is the invoices that are not settled, worst first: over-recorded
// before overdue, overdue before the rest.
//
// What is NOT here matters as much as what is. An invoice in this list may be
// unpaid, or may have been paid in cash three weeks ago by somebody who never
// wrote it down. The list distinguishes the two states it can distinguish —
// nothing recorded, part recorded — and refuses to call either of them unpaid.
func (l *Ledger) PendingDues(asOf Date) []InvoiceState {
	var out []InvoiceState
	for _, state := range l.Invoices(asOf) {
		switch state.Settlement {
		case SettlementNotRecorded, SettlementPartRecorded, SettlementOverRecorded:
			out = append(out, state)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(s InvoiceState) int {
			if s.Settlement == SettlementOverRecorded {
				return 0
			}
			if s.Overdue {
				return 1
			}
			return 2
		}
		if rank(out[i]) != rank(out[j]) {
			return rank(out[i]) < rank(out[j])
		}
		if out[i].DaysOverdue != out[j].DaysOverdue {
			return out[i].DaysOverdue > out[j].DaysOverdue
		}
		return out[i].Row < out[j].Row
	})
	if out == nil {
		out = []InvoiceState{}
	}
	return out
}

// DuesSummary is the count of invoices in each state, with the honest wording
// for an empty list. An empty pending-dues list is the single most dangerous
// thing this tool can show: it reads as "everybody has paid" and it means
// nothing of the kind.
type DuesSummary struct {
	AsOf         Date       `json:"asOf"`
	Invoices     int        `json:"invoices"`
	NotRecorded  int        `json:"notRecorded"`
	PartRecorded int        `json:"partRecorded"`
	MarkedPaid   int        `json:"markedPaid"`
	Reconciled   int        `json:"reconciled"`
	OverRecorded int        `json:"overRecorded"`
	Voided       int        `json:"voided"`
	Outstanding  Amount     `json:"outstanding"`
	Says         string     `json:"says"`
	DerivedFrom  Derivation `json:"derivedFrom"`
}

// SummariseDues counts the states and says what the counts do and do not mean.
func (l *Ledger) SummariseDues(asOf Date) DuesSummary {
	out := DuesSummary{AsOf: asOf, Outstanding: Zero(l.Firm.Currency)}
	var rows []int
	for _, state := range l.Invoices(asOf) {
		out.Invoices++
		rows = append(rows, state.DerivedFrom.Rows...)
		switch state.Settlement {
		case SettlementNotRecorded:
			out.NotRecorded++
		case SettlementPartRecorded:
			out.PartRecorded++
		case SettlementMarkedPaid:
			out.MarkedPaid++
		case SettlementReconciled:
			out.Reconciled++
		case SettlementOverRecorded:
			out.OverRecorded++
		case SettlementVoided:
			out.Voided++
		}
		if state.Settlement == SettlementNotRecorded || state.Settlement == SettlementPartRecorded {
			if sum, err := out.Outstanding.Add(state.Outstanding); err == nil {
				out.Outstanding = sum
			}
		}
	}

	switch {
	case out.Invoices == 0:
		out.Says = "There are no invoices on the register at all. This is an empty register, not a firm with nothing outstanding."
	case out.NotRecorded == 0 && out.PartRecorded == 0 && out.OverRecorded == 0:
		out.Says = fmt.Sprintf("Every one of the %d invoices on the register has its full amount marked paid by somebody. That is what has been RECORDED. It is not confirmation that the money arrived: %d of them have been reconciled against a named source and %d have not.",
			out.Invoices, out.Reconciled, out.MarkedPaid)
	default:
		out.Says = fmt.Sprintf("%s is unaccounted for across %d invoice(s) with nothing recorded and %d part recorded. Unaccounted for is not the same as unpaid — some of these may have been collected by somebody who has not written it down yet.",
			out.Outstanding.Display(), out.NotRecorded, out.PartRecorded)
	}
	if out.OverRecorded > 0 {
		out.Says += fmt.Sprintf(" %d invoice(s) have MORE recorded against them than was invoiced; those are errors and are listed first.", out.OverRecorded)
	}

	rows = uniqueSorted(rows)
	out.DerivedFrom = Derivation{
		Rows: rows,
		Says: fmt.Sprintf("Counted by replaying register row(s) %s. No count or total here is stored.", rowList(rows)),
	}
	return out
}

func uniqueSorted(rows []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, row := range rows {
		if row != 0 && !seen[row] {
			seen[row] = true
			out = append(out, row)
		}
	}
	sort.Ints(out)
	return out
}

// rowList prints a row list compactly, and says so when there are none.
func rowList(rows []int) string {
	if len(rows) == 0 {
		return "(none)"
	}
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		parts = append(parts, "#"+fmt.Sprint(row))
	}
	return strings.Join(parts, ", ")
}
