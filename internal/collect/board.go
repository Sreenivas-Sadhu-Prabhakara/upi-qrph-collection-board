package collect

import (
	"fmt"
	"sort"
	"strings"
)

// The daily collection board.
//
// One day, one row per technician, cash in one column and digital in another.
// That split is the point of the board: a technician who collects ₹40,000 a
// week of which ₹38,000 is cash, on a round where everybody else is two thirds
// digital, is a pattern an owner can see here and act on. The tool draws no
// conclusion from it — it cannot — it just stops the pattern being invisible.
//
// Every figure on this board is produced by replaying the register. There is
// no stored running total anywhere in this tool, and no code path that writes
// one. Delete the board and it comes back identical; append a reversal and it
// changes the same way the rows did.

// BoardRow is one technician's day.
type BoardRow struct {
	Actor string `json:"actor"`
	Role  Role   `json:"role"`

	Cash    Amount `json:"cash"`
	Digital Amount `json:"digital"`
	Other   Amount `json:"other"`
	Total   Amount `json:"total"`

	CashCount    int `json:"cashCount"`
	DigitalCount int `json:"digitalCount"`
	OtherCount   int `json:"otherCount"`

	// CashShare is the percentage of the row's total taken in cash, rounded
	// down to a whole percent for display only — the money figures it is
	// derived from are exact.
	CashShare int `json:"cashShare"`

	Reconciled   Amount `json:"reconciled"`
	Unreconciled Amount `json:"unreconciled"`

	// ReversedToday is money this person recorded and somebody then reversed.
	// It is not in Total; it is shown because a technician whose entries keep
	// being reversed is worth looking at.
	Reversed      Amount `json:"reversed"`
	ReversedCount int    `json:"reversedCount"`

	Collections []CollectionView `json:"collections"`
	Reversals   []CollectionView `json:"reversals"`

	DerivedFrom Derivation `json:"derivedFrom"`
}

// Board is a day's collections across the firm.
type Board struct {
	On       Date       `json:"on"`
	Currency Currency   `json:"currency"`
	Rows     []BoardRow `json:"rows"`
	Totals   BoardRow   `json:"totals"`
	// Says is the sentence printed above the figures. It never uses the word
	// confirmed.
	Says        string     `json:"says"`
	DerivedFrom Derivation `json:"derivedFrom"`
}

// BoardOn builds the board for one day.
//
// The day is the day the money is SAID to have changed hands —
// Entry.CollectedOn, the technician's own claim — not the day the row was
// typed. A collection entered on Monday for Saturday's cash belongs to
// Saturday's board, which is the only grouping that lets an owner reconcile a
// day's takings against a day's jobs. The row also carries the recording time,
// so an entry typed three days late is visible as one.
func (l *Ledger) BoardOn(day Date) Board {
	currency := l.Firm.Currency
	board := Board{On: day, Currency: currency, Rows: []BoardRow{}}

	byActor := map[string]*BoardRow{}
	var rows []int

	blank := func(actor string) *BoardRow {
		if existing, found := byActor[actor]; found {
			return existing
		}
		role := RoleTechnician
		if known, found := l.ActorNamed(actor); found {
			role = known.Role
		}
		fresh := &BoardRow{
			Actor:        actor,
			Role:         role,
			Cash:         Zero(currency),
			Digital:      Zero(currency),
			Other:        Zero(currency),
			Total:        Zero(currency),
			Reconciled:   Zero(currency),
			Unreconciled: Zero(currency),
			Reversed:     Zero(currency),
			Collections:  []CollectionView{},
			Reversals:    []CollectionView{},
		}
		byActor[actor] = fresh
		return fresh
	}

	for _, entry := range l.Entries {
		if entry.Kind != KindCollection || !entry.CollectedOn.Equal(day) {
			continue
		}
		view := l.collectionView(entry)
		row := blank(entry.Actor)
		row.DerivedFrom.Rows = append(row.DerivedFrom.Rows, entry.Seq)
		rows = append(rows, entry.Seq)

		if view.Reversed {
			row.Reversals = append(row.Reversals, view)
			row.ReversedCount++
			if sum, err := row.Reversed.Add(view.Amount); err == nil {
				row.Reversed = sum
			}
			row.DerivedFrom.Rows = append(row.DerivedFrom.Rows, view.ReversedByRow)
			rows = append(rows, view.ReversedByRow)
			continue
		}

		row.Collections = append(row.Collections, view)
		switch view.Bucket {
		case BucketCash:
			row.CashCount++
			if sum, err := row.Cash.Add(view.Amount); err == nil {
				row.Cash = sum
			}
		case BucketDigital:
			row.DigitalCount++
			if sum, err := row.Digital.Add(view.Amount); err == nil {
				row.Digital = sum
			}
		default:
			row.OtherCount++
			if sum, err := row.Other.Add(view.Amount); err == nil {
				row.Other = sum
			}
		}
		if sum, err := row.Total.Add(view.Amount); err == nil {
			row.Total = sum
		}
		if view.Reconciled {
			if sum, err := row.Reconciled.Add(view.Amount); err == nil {
				row.Reconciled = sum
			}
			row.DerivedFrom.Rows = append(row.DerivedFrom.Rows, view.ReconciledByRow)
			rows = append(rows, view.ReconciledByRow)
		} else {
			if sum, err := row.Unreconciled.Add(view.Amount); err == nil {
				row.Unreconciled = sum
			}
		}
	}

	names := make([]string, 0, len(byActor))
	for name := range byActor {
		names = append(names, name)
	}
	sort.Strings(names)

	totals := BoardRow{
		Actor: "Everybody", Cash: Zero(currency), Digital: Zero(currency), Other: Zero(currency),
		Total: Zero(currency), Reconciled: Zero(currency), Unreconciled: Zero(currency),
		Reversed: Zero(currency), Collections: []CollectionView{}, Reversals: []CollectionView{},
	}
	for _, name := range names {
		row := byActor[name]
		row.CashShare = share(row.Cash, row.Total)
		row.DerivedFrom = Derivation{
			Rows: uniqueSorted(row.DerivedFrom.Rows),
			Says: describeRow(*row),
		}
		board.Rows = append(board.Rows, *row)

		totals.Cash, _ = totals.Cash.Add(row.Cash)
		totals.Digital, _ = totals.Digital.Add(row.Digital)
		totals.Other, _ = totals.Other.Add(row.Other)
		totals.Total, _ = totals.Total.Add(row.Total)
		totals.Reconciled, _ = totals.Reconciled.Add(row.Reconciled)
		totals.Unreconciled, _ = totals.Unreconciled.Add(row.Unreconciled)
		totals.Reversed, _ = totals.Reversed.Add(row.Reversed)
		totals.CashCount += row.CashCount
		totals.DigitalCount += row.DigitalCount
		totals.OtherCount += row.OtherCount
		totals.ReversedCount += row.ReversedCount
	}
	totals.CashShare = share(totals.Cash, totals.Total)
	totals.DerivedFrom = Derivation{Rows: uniqueSorted(rows), Says: describeRow(totals)}
	board.Totals = totals

	board.DerivedFrom = Derivation{
		Rows: uniqueSorted(rows),
		Says: fmt.Sprintf("Every figure on this board is the sum of register row(s) %s, replayed now. No total on it is stored anywhere.", rowList(uniqueSorted(rows))),
	}

	switch {
	case len(board.Rows) == 0:
		board.Says = fmt.Sprintf("Nobody has recorded a collection as having changed hands on %s. That does not mean nothing was collected that day — it means nothing has been written down for it.", day)
	default:
		board.Says = fmt.Sprintf("%s was marked paid across %d collection(s) on %s by %d person(s): %s in cash, %s digital, %s other. Marked paid, by the people named. Not confirmed received — this tool cannot see a bank account or a cash box.",
			totals.Total.Display(), totals.CashCount+totals.DigitalCount+totals.OtherCount, day,
			len(board.Rows), totals.Cash.Display(), totals.Digital.Display(), totals.Other.Display())
	}
	return board
}

// share is the whole-percent proportion of total taken in cash, floored. It is
// for reading at a glance only: the exact money figures sit beside it.
func share(cash, total Amount) int {
	if total.Minor <= 0 {
		return 0
	}
	return int(cash.Minor * 100 / total.Minor)
}

func describeRow(row BoardRow) string {
	return fmt.Sprintf("%s = %s cash (%d) + %s digital (%d) + %s other (%d); %s reconciled against a named source, %s not; %s reversed and excluded. Replayed from row(s) %s.",
		row.Total.Display(), row.Cash.Display(), row.CashCount,
		row.Digital.Display(), row.DigitalCount, row.Other.Display(), row.OtherCount,
		row.Reconciled.Display(), row.Unreconciled.Display(), row.Reversed.Display(),
		rowList(uniqueSorted(row.DerivedFrom.Rows)))
}

// DaysWithCollections lists the days that have something recorded against them,
// newest first, so the interface can offer them rather than making somebody
// guess at a date.
func (l *Ledger) DaysWithCollections() []Date {
	seen := map[string]Date{}
	for _, entry := range l.Entries {
		if entry.Kind == KindCollection && !entry.CollectedOn.Zero() {
			seen[entry.CollectedOn.String()] = entry.CollectedOn
		}
	}
	out := make([]Date, 0, len(seen))
	for _, day := range seen {
		out = append(out, day)
	}
	sort.Slice(out, func(i, j int) bool { return out[j].Before(out[i]) })
	return out
}

// Spread is one technician's cash-against-digital pattern over a window of
// days. The daily board answers "what came in today"; this answers the
// question an owner actually has, which is "who always brings cash".
type Spread struct {
	From        Date       `json:"from"`
	To          Date       `json:"to"`
	Rows        []BoardRow `json:"rows"`
	Totals      BoardRow   `json:"totals"`
	Says        string     `json:"says"`
	DerivedFrom Derivation `json:"derivedFrom"`
}

// SpreadOver sums the daily boards across a window. It is deliberately built
// from BoardOn rather than from its own pass over the entries, so there is one
// definition of what a day's takings are.
func (l *Ledger) SpreadOver(from, to Date) Spread {
	currency := l.Firm.Currency
	out := Spread{From: from, To: to, Rows: []BoardRow{}}
	if to.Before(from) {
		out.Says = fmt.Sprintf("The window ends on %s, before it starts on %s.", to, from)
		return out
	}

	merged := map[string]*BoardRow{}
	var rows []int
	totals := BoardRow{Actor: "Everybody", Cash: Zero(currency), Digital: Zero(currency), Other: Zero(currency),
		Total: Zero(currency), Reconciled: Zero(currency), Unreconciled: Zero(currency), Reversed: Zero(currency),
		Collections: []CollectionView{}, Reversals: []CollectionView{}}

	for day := from; !day.After(to); day = day.AddDays(1) {
		board := l.BoardOn(day)
		rows = append(rows, board.DerivedFrom.Rows...)
		for _, row := range board.Rows {
			into, found := merged[row.Actor]
			if !found {
				fresh := row
				fresh.Collections = append([]CollectionView{}, row.Collections...)
				fresh.Reversals = append([]CollectionView{}, row.Reversals...)
				merged[row.Actor] = &fresh
				continue
			}
			into.Cash, _ = into.Cash.Add(row.Cash)
			into.Digital, _ = into.Digital.Add(row.Digital)
			into.Other, _ = into.Other.Add(row.Other)
			into.Total, _ = into.Total.Add(row.Total)
			into.Reconciled, _ = into.Reconciled.Add(row.Reconciled)
			into.Unreconciled, _ = into.Unreconciled.Add(row.Unreconciled)
			into.Reversed, _ = into.Reversed.Add(row.Reversed)
			into.CashCount += row.CashCount
			into.DigitalCount += row.DigitalCount
			into.OtherCount += row.OtherCount
			into.ReversedCount += row.ReversedCount
			into.Collections = append(into.Collections, row.Collections...)
			into.Reversals = append(into.Reversals, row.Reversals...)
			into.DerivedFrom.Rows = append(into.DerivedFrom.Rows, row.DerivedFrom.Rows...)
		}
	}

	names := make([]string, 0, len(merged))
	for name := range merged {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		row := merged[name]
		row.CashShare = share(row.Cash, row.Total)
		row.DerivedFrom = Derivation{Rows: uniqueSorted(row.DerivedFrom.Rows), Says: describeRow(*row)}
		out.Rows = append(out.Rows, *row)

		totals.Cash, _ = totals.Cash.Add(row.Cash)
		totals.Digital, _ = totals.Digital.Add(row.Digital)
		totals.Other, _ = totals.Other.Add(row.Other)
		totals.Total, _ = totals.Total.Add(row.Total)
		totals.Reconciled, _ = totals.Reconciled.Add(row.Reconciled)
		totals.Unreconciled, _ = totals.Unreconciled.Add(row.Unreconciled)
		totals.Reversed, _ = totals.Reversed.Add(row.Reversed)
		totals.CashCount += row.CashCount
		totals.DigitalCount += row.DigitalCount
		totals.OtherCount += row.OtherCount
		totals.ReversedCount += row.ReversedCount
	}
	totals.CashShare = share(totals.Cash, totals.Total)
	totals.DerivedFrom = Derivation{Rows: uniqueSorted(rows), Says: describeRow(totals)}
	out.Totals = totals
	out.DerivedFrom = Derivation{Rows: uniqueSorted(rows),
		Says: fmt.Sprintf("Summed from the daily boards for %s to %s, each of which is itself replayed from row(s) %s.", from, to, rowList(uniqueSorted(rows)))}

	if len(out.Rows) == 0 {
		out.Says = fmt.Sprintf("Nothing is recorded as having changed hands between %s and %s. That is a silent register, not a quiet fortnight.", from, to)
		return out
	}
	var heavy []string
	for _, row := range out.Rows {
		if row.CashShare >= 80 && row.Total.Minor > 0 {
			heavy = append(heavy, fmt.Sprintf("%s (%d%% cash)", row.Actor, row.CashShare))
		}
	}
	out.Says = fmt.Sprintf("%s marked paid between %s and %s, %d%% of it in cash across %d person(s).",
		totals.Total.Display(), from, to, totals.CashShare, len(out.Rows))
	if len(heavy) > 0 {
		out.Says += " Mostly cash: " + strings.Join(heavy, ", ") + ". That is a pattern, not a finding — cash is how a lot of doorstep work is paid for."
	}
	return out
}
