package collect

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// Spreadsheet exports.
//
// Every money column is written twice: once as the exact integer count of minor
// units, which is the stored figure and the one to do arithmetic on, and once
// as the major-unit string a person reads. A spreadsheet that holds only the
// second will turn it into a floating point number the moment somebody sums a
// column, and the column will be a paise out.
//
// None of these files is named after a customer, an invoice or a payment
// reference. A file sitting in a downloads folder called
// "collection-INV-2026-0188-Mrs-Nair.csv" tells anybody who walks past the
// screen who owes what.

// WriteLedgerCSV writes the whole register, one row per entry, in order.
func WriteLedgerCSV(w io.Writer, l *Ledger) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"row", "kind", "recorded_at", "actor", "invoice", "customer",
		"amount_minor", "amount", "currency", "minor_unit",
		"method", "bucket", "collected_on", "evidence",
		"raised_on", "due_on", "supersedes_row", "confirms_row",
		"source", "reason", "was", "now", "note",
	}); err != nil {
		return err
	}
	for _, entry := range l.Entries {
		minor, major, currency, unit := "", "", "", ""
		if entry.Amount != nil {
			minor = strconv.FormatInt(entry.Amount.Minor, 10)
			major = entry.Amount.String()
			currency = string(entry.Amount.Currency)
			unit = entry.Amount.Currency.MinorName()
		}
		bucket := ""
		if entry.Method != "" {
			bucket = string(entry.Method.Bucket())
		}
		if err := out.Write([]string{
			strconv.Itoa(entry.Seq), string(entry.Kind), entry.RecordedAt.Format("2006-01-02 15:04:05"),
			entry.Actor, entry.Invoice, entry.Customer,
			minor, major, currency, unit,
			string(entry.Method), bucket, entry.CollectedOn.String(), entry.Evidence,
			entry.RaisedOn.String(), entry.DueOn.String(),
			optionalRow(entry.Supersedes), optionalRow(entry.Confirms),
			entry.Source, entry.Reason, entry.Was, entry.Now, entry.Note,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func optionalRow(seq int) string {
	if seq == 0 {
		return ""
	}
	return strconv.Itoa(seq)
}

// WriteBoardCSV writes one day's collection board.
func WriteBoardCSV(w io.Writer, board Board) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"# " + board.Says}); err != nil {
		return err
	}
	if err := out.Write([]string{"# " + board.DerivedFrom.Says}); err != nil {
		return err
	}
	if err := out.Write([]string{
		"day", "actor", "role",
		"cash_minor", "cash", "cash_collections",
		"digital_minor", "digital", "digital_collections",
		"other_minor", "other", "other_collections",
		"total_minor", "total", "cash_share_percent",
		"reconciled_minor", "reconciled", "unreconciled_minor", "unreconciled",
		"reversed_minor", "reversed", "reversed_collections",
		"currency", "minor_unit", "derived_from_rows",
	}); err != nil {
		return err
	}
	rows := append(append([]BoardRow{}, board.Rows...), board.Totals)
	for _, row := range rows {
		if err := out.Write(boardRowFields(board.On.String(), row, board.Currency)); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteSpreadCSV writes a window of days summed per technician.
func WriteSpreadCSV(w io.Writer, spread Spread, currency Currency) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"# " + spread.Says}); err != nil {
		return err
	}
	if err := out.Write([]string{"# " + spread.DerivedFrom.Says}); err != nil {
		return err
	}
	if err := out.Write([]string{
		"window", "actor", "role",
		"cash_minor", "cash", "cash_collections",
		"digital_minor", "digital", "digital_collections",
		"other_minor", "other", "other_collections",
		"total_minor", "total", "cash_share_percent",
		"reconciled_minor", "reconciled", "unreconciled_minor", "unreconciled",
		"reversed_minor", "reversed", "reversed_collections",
		"currency", "minor_unit", "derived_from_rows",
	}); err != nil {
		return err
	}
	window := spread.From.String() + " to " + spread.To.String()
	rows := append(append([]BoardRow{}, spread.Rows...), spread.Totals)
	for _, row := range rows {
		if err := out.Write(boardRowFields(window, row, currency)); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func boardRowFields(when string, row BoardRow, currency Currency) []string {
	return []string{
		when, row.Actor, string(row.Role),
		strconv.FormatInt(row.Cash.Minor, 10), row.Cash.String(), strconv.Itoa(row.CashCount),
		strconv.FormatInt(row.Digital.Minor, 10), row.Digital.String(), strconv.Itoa(row.DigitalCount),
		strconv.FormatInt(row.Other.Minor, 10), row.Other.String(), strconv.Itoa(row.OtherCount),
		strconv.FormatInt(row.Total.Minor, 10), row.Total.String(), strconv.Itoa(row.CashShare),
		strconv.FormatInt(row.Reconciled.Minor, 10), row.Reconciled.String(),
		strconv.FormatInt(row.Unreconciled.Minor, 10), row.Unreconciled.String(),
		strconv.FormatInt(row.Reversed.Minor, 10), row.Reversed.String(), strconv.Itoa(row.ReversedCount),
		string(currency), currency.MinorName(), rowList(row.DerivedFrom.Rows),
	}
}

// WriteDuesCSV writes the dues, with the settlement state spelled out in full
// so a row read on its own cannot be mistaken for a receipt.
func WriteDuesCSV(w io.Writer, states []InvoiceState, summary DuesSummary) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"# " + summary.Says}); err != nil {
		return err
	}
	if err := out.Write([]string{"# " + summary.DerivedFrom.Says}); err != nil {
		return err
	}
	if err := out.Write([]string{
		"invoice", "customer", "raised_on", "raised_by", "due_on", "days_overdue",
		"amount_minor", "amount", "collected_minor", "collected",
		"reconciled_minor", "reconciled", "outstanding_minor", "outstanding",
		"currency", "minor_unit", "state", "what_the_state_means",
		"marked_paid_by", "derived_from_rows",
	}); err != nil {
		return err
	}
	for _, state := range states {
		overdue := ""
		if state.Overdue {
			overdue = strconv.Itoa(state.DaysOverdue)
		}
		if err := out.Write([]string{
			state.Invoice, state.Customer, state.RaisedOn.String(), state.RaisedBy,
			state.DueOn.String(), overdue,
			strconv.FormatInt(state.Amount.Minor, 10), state.Amount.String(),
			strconv.FormatInt(state.Collected.Minor, 10), state.Collected.String(),
			strconv.FormatInt(state.Reconciled.Minor, 10), state.Reconciled.String(),
			strconv.FormatInt(state.Outstanding.Minor, 10), state.Outstanding.String(),
			string(state.Amount.Currency), state.Amount.Currency.MinorName(),
			state.Settlement.Label(), state.Says,
			attestors(state.Collections), rowList(state.DerivedFrom.Rows),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// ExportFilename is the fixed name each export is served under. It carries no
// customer name, invoice reference or payment reference, so a file in a
// downloads folder gives nothing away.
func ExportFilename(kind string) (string, error) {
	switch kind {
	case "ledger":
		return "collection-ledger.csv", nil
	case "board":
		return "collection-board.csv", nil
	case "spread":
		return "collection-spread.csv", nil
	case "dues":
		return "pending-dues.csv", nil
	}
	return "", fmt.Errorf("%q is not an export this tool writes", kind)
}
