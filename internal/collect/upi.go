package collect

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ── THE ONE FILE THAT HOLDS THIS TOOL'S UPI LINK LAYOUT ─────────────────────
//
// Every query parameter name this tool writes into a upi:// link is in this
// file and nowhere else.
//
// WHAT IS SOURCED AND WHAT IS NOT:
//
//   - NOT SOURCED. The parameter names below. UPI is operated by the National
//     Payments Corporation of India and the deep-link parameters are set out in
//     NPCI's UPI Linking Specification. We tried to read that document at
//     npci.org.in and it was not served to us, and we would not reproduce a
//     parameter list from memory. The names used here are therefore THIS
//     TOOL'S OWN WORKING LAYOUT: widely-used conventions, not a layout we have
//     verified against the published specification.
//
//   - NOT SOURCED. Any length limit on the note or reference, any rule about
//     which parameters are mandatory, and the behaviour of any parameter this
//     tool does not write. This tool writes a deliberately small set and omits
//     everything it cannot attribute — there is no signature parameter here,
//     no mode, no organisation identifier, because a payload field we cannot
//     explain is worse than a payload field that is absent.
//
// Because of this the tool stamps every UPI link UNVERIFIED until the operator
// has opened one with a real UPI application and recorded that they did. Until
// then the interface says, in so many words, that this layout has not been
// shown to work. This tool claims no application compatibility it has not
// demonstrated. See Firm.UPIProven.
//
// This tool never contacts UPI, NPCI, a bank or a payment service provider. It
// writes a link and draws a code; the customer's own application does the rest,
// on the customer's own device, and tells this tool nothing. That is why no
// payment here is ever "confirmed" — see ledger.go.
//
// ─────────────────────────────────────────────────────────────────────────────

// UPI link query parameters. Unverified: see the note above.
const (
	upiScheme     = "upi"
	upiHost       = "pay"
	paramPayee    = "pa" // payee address — the virtual payment address
	paramName     = "pn" // payee name
	paramAmount   = "am" // amount, major units
	paramCurr     = "cu" // currency, alphabetic code
	paramNote     = "tn" // transaction note
	paramRef      = "tr" // transaction reference identifier
	paramCategory = "mc" // merchant category code
)

// upiNoteLimit is this tool's own cap on the note, not a published limit. A
// long note is truncated by some applications and shown in full by others, so
// the tool keeps it short and predictable rather than guessing where the real
// boundary is.
const upiNoteLimit = 50

// vpaPattern is a deliberately permissive shape check: something, an @, and a
// handle. We do not know and will not guess the exact character set NPCI
// permits, so this refuses the obvious mistakes — a blank, an e-mail-looking
// address with no handle, a space in the middle — and accepts everything else.
var vpaPattern = regexp.MustCompile(`^[A-Za-z0-9.\-_]{2,64}@[A-Za-z0-9.\-_]{2,64}$`)

// UPIRequest is everything a per-invoice UPI link needs. The payee address and
// name come from the firm's stored settings and never from the request a
// technician makes — see Firm.UPI and BuildUPI's caller.
type UPIRequest struct {
	PayeeVPA     string
	PayeeName    string
	Amount       Amount
	HasAmount    bool
	Note         string
	Reference    string
	CategoryCode string
}

// BuildUPI assembles the link.
//
// Every value is percent-encoded with net/url, so an ampersand or a space in a
// customer reference cannot inject a parameter — a payee address smuggled into
// a note would otherwise be a way to redirect the money.
func BuildUPI(req UPIRequest) (string, error) {
	if err := validateUPI(req); err != nil {
		return "", err
	}

	values := url.Values{}
	values.Set(paramPayee, req.PayeeVPA)
	values.Set(paramName, req.PayeeName)
	values.Set(paramCurr, string(req.Amount.Currency))
	if req.HasAmount {
		values.Set(paramAmount, req.Amount.String())
	}
	if req.Reference != "" {
		values.Set(paramRef, req.Reference)
	}
	if req.Note != "" {
		values.Set(paramNote, req.Note)
	}
	if req.CategoryCode != "" {
		values.Set(paramCategory, req.CategoryCode)
	}

	link := url.URL{Scheme: upiScheme, Host: upiHost, RawQuery: values.Encode()}
	return link.String(), nil
}

func validateUPI(req UPIRequest) error {
	if !vpaPattern.MatchString(req.PayeeVPA) {
		return fmt.Errorf("%q does not look like a virtual payment address — it should read something like firmname@bankhandle", req.PayeeVPA)
	}
	if strings.TrimSpace(req.PayeeName) == "" {
		return errors.New("a UPI link needs the payee name registered against that address")
	}
	if req.Amount.Currency != INR {
		return fmt.Errorf("UPI settles in Indian rupees; this invoice is in %s, so use the QR Ph rail or record the collection another way", req.Amount.Currency)
	}
	if req.HasAmount {
		if err := req.Amount.Validate(); err != nil {
			return err
		}
	}
	if len([]rune(req.Note)) > upiNoteLimit {
		return fmt.Errorf("the note is %d characters; this tool keeps it to %d", len([]rune(req.Note)), upiNoteLimit)
	}
	if req.CategoryCode != "" && len(req.CategoryCode) != 4 {
		return fmt.Errorf("a merchant category code is four digits; %q is %d characters", req.CategoryCode, len(req.CategoryCode))
	}
	return nil
}
