package collect

import (
	"errors"
	"fmt"
	"strings"
)

// ── THE ONE FILE THAT HOLDS THIS TOOL'S QR Ph PAYLOAD LAYOUT ────────────────
//
// Every data-object number, every length rule and every field order this tool
// uses for a merchant-presented QR Ph payload is in this file and nowhere else.
// If a number here is wrong, it is wrong in one place and fixed in one place.
//
// WHAT IS SOURCED AND WHAT IS NOT — read this before relying on a payload:
//
//   - SOURCED. The Philippine national QR code standard, QR Ph, was adopted by
//     Bangko Sentral ng Pilipinas Circular No. 1055, Series of 2019,
//     "Adoption of a National Quick Response (QR) Code Standard". We read the
//     circular itself at bsp.gov.ph. QR Ph has a merchant-presented and a
//     customer-presented form; this tool produces the merchant-presented one,
//     the code a technician shows a customer to scan.
//
//   - SOURCED. The checksum. CRC-16/CCITT-FALSE, parameters and an independent
//     test vector from the CRC RevEng catalogue. See crc.go.
//
//   - NOT SOURCED. The data-object numbering below. QR Ph is built on the
//     EMVCo "QR Code Specification for Payment Systems: Merchant-Presented
//     Mode", and that specification is behind EMVCo membership. We could not
//     read it, and we could not find an accessible publication of the tag table
//     that we were willing to cite. The numbering, the two-digit decimal length
//     encoding and the field order used here are therefore THIS TOOL'S OWN
//     WORKING LAYOUT. They are widely-held conventions, not a layout we have
//     verified against the published specification.
//
//   - NOT SOURCED. The merchant account template number a given Philippine
//     participant expects inside the 02–51 range, and what goes inside it. That
//     is assigned per scheme, and we have no published list. The operator
//     supplies both the template number and its contents, from what their own
//     acquiring bank told them.
//
// Because of the third and fourth points the tool stamps every QR Ph payload
// UNVERIFIED until the operator has scanned one with a real banking
// application and recorded that they did. Until then the interface says, in so
// many words, that this layout has not been shown to work. This tool claims no
// banking-application compatibility it has not demonstrated, and neither should
// anybody reading its output. See Firm.QRPHProven.
//
// ─────────────────────────────────────────────────────────────────────────────

// Root-level data object identifiers. Unverified: see the note above.
const (
	tagPayloadFormat   = "00" // payload format indicator
	tagInitiationMode  = "01" // point of initiation method
	tagMerchantCat     = "52" // merchant category code
	tagCurrency        = "53" // transaction currency, ISO 4217 numeric
	tagAmount          = "54" // transaction amount, major units
	tagCountry         = "58" // country code, ISO 3166-1 alpha-2
	tagMerchantName    = "59" // merchant name
	tagMerchantCity    = "60" // merchant city
	tagAdditionalData  = "62" // additional data field template
	tagCRC             = "63" // the checksum, always last
	tagAccountFirst    = 2    // first merchant account information template
	tagAccountLast     = 51   // last merchant account information template
	tagAdditionalBill  = "01" // bill number, inside 62
	tagAdditionalRef   = "05" // reference label, inside 62
	tagAdditionalTerm  = "07" // terminal label, inside 62
	tagAdditionalPurp  = "08" // purpose of transaction, inside 62
	payloadFormatValue = "01" // the only payload format version this tool writes
	initiationDynamic  = "12" // a code carrying one invoice and one amount
	initiationStatic   = "11" // a code carrying no amount, reusable
)

// maxObjectValue is the longest value a two-digit decimal length can express.
// A payload that needs more than this cannot be written at all, which is a
// failure the caller is told about rather than a value this tool truncates.
const maxObjectValue = 99

// QRPHRequest is everything a merchant-presented QR Ph payload needs. The
// merchant identity comes from the firm's stored settings and never from the
// request a technician makes — see Firm.QRPH and BuildQRPH's caller.
type QRPHRequest struct {
	// AccountTemplate is the 02–51 data object the acquiring bank told the
	// firm to use, as a two-digit string.
	AccountTemplate string
	// AccountObjects are the nested objects inside that template, in the order
	// the acquiring bank gave them: identifier then value.
	AccountObjects []QRPHObject
	MerchantName   string
	MerchantCity   string
	CategoryCode   string
	Currency       Currency
	// Amount is the invoice amount. A zero amount writes a static code with no
	// amount object at all, rather than an amount of nothing.
	Amount      Amount
	HasAmount   bool
	BillNumber  string
	ReferenceID string
	Terminal    string
	Purpose     string
}

// QRPHObject is one nested identifier-and-value pair inside the merchant
// account template, exactly as the acquiring bank specified it.
type QRPHObject struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

// BuildQRPH assembles the payload and appends its checksum.
//
// The checksum is computed over the whole payload INCLUDING the checksum
// object's own identifier and length — the four characters "6304" — because
// those characters are part of the data a reader sees before it reaches the
// four hexadecimal digits. This is the part of the layout most often got wrong
// and it is tested directly in emv_test.go.
func BuildQRPH(req QRPHRequest) (string, error) {
	if err := validateQRPH(req); err != nil {
		return "", err
	}

	var b strings.Builder
	write := func(id, value string) error {
		if value == "" {
			return nil
		}
		if len(value) > maxObjectValue {
			return fmt.Errorf("data object %s is %d characters, and a two-digit length cannot carry more than %d", id, len(value), maxObjectValue)
		}
		fmt.Fprintf(&b, "%s%02d%s", id, len(value), value)
		return nil
	}

	if err := write(tagPayloadFormat, payloadFormatValue); err != nil {
		return "", err
	}
	mode := initiationStatic
	if req.HasAmount {
		mode = initiationDynamic
	}
	if err := write(tagInitiationMode, mode); err != nil {
		return "", err
	}

	// The merchant account template, with its nested objects assembled first so
	// the template's own length is the length of what it actually contains.
	var nested strings.Builder
	for _, object := range req.AccountObjects {
		if len(object.Value) > maxObjectValue {
			return "", fmt.Errorf("account object %s is %d characters, and a two-digit length cannot carry more than %d", object.ID, len(object.Value), maxObjectValue)
		}
		fmt.Fprintf(&nested, "%s%02d%s", object.ID, len(object.Value), object.Value)
	}
	if err := write(req.AccountTemplate, nested.String()); err != nil {
		return "", err
	}

	if err := write(tagMerchantCat, req.CategoryCode); err != nil {
		return "", err
	}
	if err := write(tagCurrency, req.Currency.ISONumeric()); err != nil {
		return "", err
	}
	if req.HasAmount {
		if err := write(tagAmount, req.Amount.String()); err != nil {
			return "", err
		}
	}
	if err := write(tagCountry, req.Currency.CountryCode()); err != nil {
		return "", err
	}
	if err := write(tagMerchantName, req.MerchantName); err != nil {
		return "", err
	}
	if err := write(tagMerchantCity, req.MerchantCity); err != nil {
		return "", err
	}

	var additional strings.Builder
	addWrite := func(id, value string) error {
		if value == "" {
			return nil
		}
		if len(value) > maxObjectValue {
			return fmt.Errorf("additional data object %s is %d characters, and a two-digit length cannot carry more than %d", id, len(value), maxObjectValue)
		}
		fmt.Fprintf(&additional, "%s%02d%s", id, len(value), value)
		return nil
	}
	if err := addWrite(tagAdditionalBill, req.BillNumber); err != nil {
		return "", err
	}
	if err := addWrite(tagAdditionalRef, req.ReferenceID); err != nil {
		return "", err
	}
	if err := addWrite(tagAdditionalTerm, req.Terminal); err != nil {
		return "", err
	}
	if err := addWrite(tagAdditionalPurp, req.Purpose); err != nil {
		return "", err
	}
	if err := write(tagAdditionalData, additional.String()); err != nil {
		return "", err
	}

	// The checksum object's identifier and its length go in before the digits
	// are computed, and the digits cover them.
	b.WriteString(tagCRC)
	b.WriteString("04")
	payload := b.String()
	return payload + CRCHex([]byte(payload)), nil
}

func validateQRPH(req QRPHRequest) error {
	if _, err := ParseCurrency(string(req.Currency)); err != nil {
		return err
	}
	if strings.TrimSpace(req.MerchantName) == "" {
		return errors.New("a QR Ph payload needs the merchant name your acquiring bank registered")
	}
	if strings.TrimSpace(req.MerchantCity) == "" {
		return errors.New("a QR Ph payload needs the merchant city your acquiring bank registered")
	}
	if err := checkTemplateNumber(req.AccountTemplate); err != nil {
		return err
	}
	if len(req.AccountObjects) == 0 {
		return errors.New("a QR Ph payload needs the merchant account objects your acquiring bank gave you; this tool has no list of them and will not invent one")
	}
	for _, object := range req.AccountObjects {
		if !isTwoDigits(object.ID) {
			return fmt.Errorf("%q is not a two-digit data object identifier", object.ID)
		}
		if strings.TrimSpace(object.Value) == "" {
			return fmt.Errorf("account object %s has no value", object.ID)
		}
		if err := checkPrintable(object.Value); err != nil {
			return err
		}
	}
	if req.CategoryCode != "" && len(req.CategoryCode) != 4 {
		return fmt.Errorf("a merchant category code is four digits; %q is %d characters", req.CategoryCode, len(req.CategoryCode))
	}
	for _, field := range []string{req.MerchantName, req.MerchantCity, req.CategoryCode, req.BillNumber, req.ReferenceID, req.Terminal, req.Purpose} {
		if err := checkPrintable(field); err != nil {
			return err
		}
	}
	if req.HasAmount {
		if err := req.Amount.Validate(); err != nil {
			return err
		}
		if req.Amount.Currency != req.Currency {
			return fmt.Errorf("the amount is in %s but the payload is in %s", req.Amount.Currency, req.Currency)
		}
	}
	return nil
}

func checkTemplateNumber(raw string) error {
	if !isTwoDigits(raw) {
		return fmt.Errorf("%q is not a two-digit merchant account template identifier", raw)
	}
	n := int(raw[0]-'0')*10 + int(raw[1]-'0')
	if n < tagAccountFirst || n > tagAccountLast {
		return fmt.Errorf("merchant account information goes in data object %02d to %02d; %q is outside that range",
			tagAccountFirst, tagAccountLast, raw)
	}
	return nil
}

func isTwoDigits(s string) bool { return len(s) == 2 && allDigits(s) }

// checkPrintable refuses anything outside printable ASCII. The payload is
// transported as a string of characters and a control character or a non-ASCII
// byte in it would be carried into the code and rejected — or worse, silently
// mangled — by whatever reads it. Refusing loudly beats emitting a code that
// will not scan.
func checkPrintable(value string) error {
	for _, r := range value {
		if r < 0x20 || r > 0x7E {
			return fmt.Errorf("%q contains a character a QR Ph payload cannot carry; use plain printable ASCII", value)
		}
	}
	return nil
}
