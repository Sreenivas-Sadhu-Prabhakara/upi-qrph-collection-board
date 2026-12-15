package collect

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/upi-qrph-collection-board/internal/collect/qr"
)

// Rail is which payment network a code is for.
type Rail string

const (
	// RailUPI is a upi:// link, for rupee collections in India.
	RailUPI Rail = "upi"
	// RailQRPH is a merchant-presented QR Ph payload, for peso collections in
	// the Philippines.
	RailQRPH Rail = "qrph"
)

// ParseRail refuses anything else.
func ParseRail(raw string) (Rail, error) {
	switch Rail(strings.ToLower(strings.TrimSpace(raw))) {
	case RailUPI:
		return RailUPI, nil
	case RailQRPH:
		return RailQRPH, nil
	}
	return "", fmt.Errorf("%q is not a payment rail this tool draws a code for: use upi or qrph", raw)
}

// referenceSafe strips a reference down to what a payload can carry. An invoice
// reference is typed by a person and could hold anything.
var referenceSafe = regexp.MustCompile(`[^A-Za-z0-9]+`)

// PaymentCode is a code for one invoice: the payload a customer's application
// reads, the symbol, and the warnings that have to travel with it.
type PaymentCode struct {
	Rail    Rail   `json:"rail"`
	Invoice string `json:"invoice"`
	// Payload is the exact string the symbol encodes, shown in the interface so
	// an operator can read it, check it and send it to their bank if a code is
	// refused.
	Payload string `json:"payload"`
	// Payee is the destination, read from the firm's stored settings and
	// nowhere else, repeated here so the person holding the phone can see
	// where the money is going before they show it to a customer.
	Payee  string `json:"payee"`
	Amount Amount `json:"amount"`
	// Version and Mask describe the symbol, for anyone comparing two codes.
	Version int `json:"version"`
	Mask    int `json:"mask"`
	// SVG is the symbol as a self-contained image.
	SVG string `json:"svg"`
	// LayoutProven is whether anybody has ever confirmed that a code from this
	// tool, on this rail, was accepted by a real payment application.
	LayoutProven ProofStamp `json:"layoutProven"`
	// Warnings are the things that must be read before this code is shown to a
	// customer. There is always at least one.
	Warnings []string `json:"warnings"`
}

// CodeFor builds the code for an invoice on a rail.
//
// THE PAYEE COMES FROM THE FIRM AND FROM NOWHERE ELSE. This function takes a
// Firm, an invoice and a rail. There is no parameter through which a caller can
// supply a payee, a merchant name, an account template or an account object,
// and the interface's request carries none either. A technician at a doorstep
// therefore cannot point a generated code at their own address: to do that they
// would have to change the firm's settings, which only an owner can do and
// which appends a row to the register saying what it was changed from and to.
//
// This is the whole of the defence, and it is a real one — but it is
// accountability, not prevention. Somebody with the data file and a text editor
// can do what they like. The README says so.
func CodeFor(firm Firm, invoice InvoiceState, rail Rail) (PaymentCode, error) {
	out := PaymentCode{Rail: rail, Invoice: invoice.Invoice, Amount: invoice.Outstanding, Warnings: []string{}}
	if !out.Amount.Positive() {
		return out, fmt.Errorf("invoice %s has nothing outstanding on it to collect", invoice.Invoice)
	}

	reference := referenceSafe.ReplaceAllString(invoice.Invoice, "")
	if len([]rune(reference)) > 30 {
		reference = string([]rune(reference)[:30])
	}

	switch rail {
	case RailUPI:
		if !firm.HasUPIPayee() {
			return out, fmt.Errorf("no UPI address is set for %s — an owner sets it once under Settings, and until then this tool will not draw a code, because a code with nobody's address on it is worse than no code", firmName(firm))
		}
		note := "Invoice " + invoice.Invoice
		if len([]rune(note)) > upiNoteLimit {
			note = string([]rune(note)[:upiNoteLimit])
		}
		payload, err := BuildUPI(UPIRequest{
			PayeeVPA:     firm.UPI.VPA,
			PayeeName:    firm.UPI.Name,
			Amount:       out.Amount,
			HasAmount:    true,
			Note:         note,
			Reference:    reference,
			CategoryCode: firm.CategoryCode,
		})
		if err != nil {
			return out, err
		}
		out.Payload = payload
		out.Payee = firm.UPI.VPA + " (" + firm.UPI.Name + ")"
		out.LayoutProven = firm.UPIProven
	case RailQRPH:
		if !firm.HasQRPHPayee() {
			return out, fmt.Errorf("no QR Ph merchant identity is set for %s — an owner enters the account template and objects their acquiring bank gave them, under Settings", firmName(firm))
		}
		payload, err := BuildQRPH(QRPHRequest{
			AccountTemplate: firm.QRPH.AccountTemplate,
			AccountObjects:  firm.QRPH.AccountObjects,
			MerchantName:    firm.QRPH.MerchantName,
			MerchantCity:    firm.QRPH.MerchantCity,
			CategoryCode:    firm.CategoryCode,
			Currency:        out.Amount.Currency,
			Amount:          out.Amount,
			HasAmount:       true,
			BillNumber:      reference,
			ReferenceID:     reference,
			Terminal:        firm.Terminal,
		})
		if err != nil {
			return out, err
		}
		out.Payload = payload
		out.Payee = firm.QRPH.MerchantName + ", " + firm.QRPH.MerchantCity + " (template " + firm.QRPH.AccountTemplate + ")"
		out.LayoutProven = firm.QRPHProven
	default:
		return out, fmt.Errorf("%q is not a payment rail this tool draws a code for", rail)
	}

	symbol, err := qr.Encode([]byte(out.Payload))
	if err != nil {
		return out, err
	}
	out.Version, out.Mask = symbol.Version, symbol.Mask
	out.SVG = symbol.SVG(fmt.Sprintf("%s payment code for invoice %s, %s", railLabel(rail), invoice.Invoice, out.Amount.Display()))

	out.Warnings = append(out.Warnings,
		"Showing this code does not collect anything. Nothing in this tool can see whether the customer's payment went through: it makes no network call of any kind. Somebody still has to mark the invoice paid, under their own name, against a reference they can read back.")

	if !out.LayoutProven.Proven {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"UNVERIFIED LAYOUT. This tool's %s payload layout could not be checked against the published specification, which is not public. Scan this code once with a real payment application before you use it with a customer, then record that you did under Settings. Until that is recorded, treat this code as untested.",
			railLabel(rail)))
	} else {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"Layout checked by %s on %s with %s. That is one person's test of one code, not a certification.",
			out.LayoutProven.By, out.LayoutProven.On, out.LayoutProven.App))
	}
	return out, nil
}

func railLabel(rail Rail) string {
	if rail == RailQRPH {
		return "QR Ph"
	}
	return "UPI"
}

func firmName(firm Firm) string {
	if strings.TrimSpace(firm.Name) == "" {
		return "your firm"
	}
	return firm.Name
}

// RailsFor is which rails are usable for a currency, so the interface offers
// what can work rather than what cannot. UPI settles in rupees and QR Ph in
// pesos; the tool does not pretend either crosses the other's border.
func RailsFor(currency Currency) []Rail {
	switch currency {
	case INR:
		return []Rail{RailUPI}
	case PHP:
		return []Rail{RailQRPH}
	}
	return []Rail{}
}
