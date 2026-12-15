package collect

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money in this tool is an integer count of minor units — paise for the rupee,
// centavos for the peso — and never a binary floating point number. A float
// cannot hold 0.10 exactly, and a collection board whose totals drift by a
// paise is a board nobody trusts.
//
// There is no rounding anywhere in this tool. Every figure on the board is a
// sum of amounts that were typed in, and addition of integers is exact. The one
// place a decision could have been needed — a customer typing more decimal
// places than the currency has — is resolved by refusing the input rather than
// rounding it, because silently turning ₹100.005 into ₹100.01 is the tool
// deciding where somebody else's half paise went. See ParseAmount.

// Currency is one of the two this tool knows. Both happen to have two decimal
// places, but the exponent is read from the currency rather than assumed, so a
// third market would not quietly inherit the wrong one.
type Currency string

const (
	// INR is the Indian rupee, minor unit the paise.
	INR Currency = "INR"
	// PHP is the Philippine peso, minor unit the centavo.
	PHP Currency = "PHP"
)

// ParseCurrency rejects anything this tool does not hold a minor-unit exponent
// for, rather than guessing two decimal places.
func ParseCurrency(raw string) (Currency, error) {
	switch Currency(strings.ToUpper(strings.TrimSpace(raw))) {
	case INR:
		return INR, nil
	case PHP:
		return PHP, nil
	}
	return "", fmt.Errorf("%q is not a currency this tool knows: use INR or PHP", raw)
}

// Exponent is how many decimal places the currency has.
func (c Currency) Exponent() int {
	switch c {
	case INR, PHP:
		return 2
	}
	return 0
}

// Symbol is what the interface prints in front of a figure.
func (c Currency) Symbol() string {
	switch c {
	case INR:
		return "₹"
	case PHP:
		return "₱"
	}
	return string(c)
}

// MinorName is what one hundredth of the unit is called, printed beside every
// stored figure so the unit is explicit in the interface and not only in the
// data model.
func (c Currency) MinorName() string {
	switch c {
	case INR:
		return "paise"
	case PHP:
		return "centavos"
	}
	return "minor units"
}

// ISONumeric is the ISO 4217 three-digit numeric code, which is what an
// EMVCo-based QR payload carries in its transaction currency object — the
// alphabetic code goes in a UPI link, the numeric code goes in a QR Ph payload.
func (c Currency) ISONumeric() string {
	switch c {
	case INR:
		return "356"
	case PHP:
		return "608"
	}
	return ""
}

// CountryCode is the ISO 3166-1 alpha-2 code of the market the currency
// belongs to, carried in an EMVCo-based payload's country object.
func (c Currency) CountryCode() string {
	switch c {
	case INR:
		return "IN"
	case PHP:
		return "PH"
	}
	return ""
}

// Amount is a quantity of money: an integer count of minor units together with
// the currency those units belong to. The JSON carries both, so a figure read
// back out of the data file can never be mistaken for a different currency or
// for a major-unit figure.
type Amount struct {
	Minor    int64    `json:"minor"`
	Currency Currency `json:"currency"`
}

// Zero is an amount of nothing in a currency.
func Zero(c Currency) Amount { return Amount{Minor: 0, Currency: c} }

// FromMinor builds an amount from a count of minor units.
func FromMinor(minor int64, c Currency) Amount { return Amount{Minor: minor, Currency: c} }

// maxMinor caps what this tool will hold: a hundred billion minor units, which
// is a thousand million rupees. Anything larger is a typing mistake, and
// refusing it keeps every sum on the board far inside int64 even after a very
// long ledger.
const maxMinor = int64(100_000_000_000)

// ParseAmount reads a major-unit figure as typed by a person — "1234.50",
// "1234.5", "1,234.50", "1234" — and returns the exact count of minor units.
//
// It performs no rounding. More decimal places than the currency has is an
// error, not something to round: the operator is told to type an amount the
// currency can actually hold. This is the whole of this tool's rounding rule
// and it is tested in money_test.go.
func ParseAmount(raw string, c Currency) (Amount, error) {
	if _, err := ParseCurrency(string(c)); err != nil {
		return Amount{}, err
	}
	text := strings.TrimSpace(raw)
	text = strings.ReplaceAll(text, ",", "")
	text = strings.ReplaceAll(text, " ", "")
	text = strings.TrimPrefix(text, c.Symbol())
	if text == "" {
		return Amount{}, errors.New("no amount was given")
	}
	if strings.HasPrefix(text, "+") {
		text = text[1:]
	}
	negative := false
	if strings.HasPrefix(text, "-") {
		negative, text = true, text[1:]
	}

	whole, fraction, hasPoint := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if !allDigits(whole) || (hasPoint && !allDigits(fraction)) {
		return Amount{}, fmt.Errorf("%q is not an amount: type digits and at most one decimal point", raw)
	}
	exponent := c.Exponent()
	if len(fraction) > exponent {
		return Amount{}, fmt.Errorf("%q has %d decimal places but the %s has %d — this tool will not round an amount for you, so type a figure the currency can hold",
			raw, len(fraction), c, exponent)
	}
	for len(fraction) < exponent {
		fraction += "0"
	}

	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return Amount{}, fmt.Errorf("%q is larger than this tool will hold", raw)
	}
	scale := int64(1)
	for i := 0; i < exponent; i++ {
		scale *= 10
	}
	if units > maxMinor/scale {
		return Amount{}, fmt.Errorf("%q is larger than this tool will hold", raw)
	}
	minor := units * scale
	if exponent > 0 {
		part, err := strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return Amount{}, fmt.Errorf("%q is not an amount", raw)
		}
		minor += part
	}
	if negative {
		minor = -minor
	}
	return Amount{Minor: minor, Currency: c}, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// String is the major-unit form with the currency's full number of decimal
// places and no grouping — "1234.50". This exact form is what goes into a
// payment payload's amount field, so it is produced once, here.
func (a Amount) String() string {
	exponent := a.Currency.Exponent()
	minor := a.Minor
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	if exponent == 0 {
		return sign + strconv.FormatInt(minor, 10)
	}
	scale := int64(1)
	for i := 0; i < exponent; i++ {
		scale *= 10
	}
	return fmt.Sprintf("%s%d.%0*d", sign, minor/scale, exponent, minor%scale)
}

// Display is the form the interface prints: the symbol, grouped digits in the
// Indian or Western convention as the currency requires, and the decimals.
func (a Amount) Display() string {
	text := a.String()
	sign := ""
	if strings.HasPrefix(text, "-") {
		sign, text = "-", text[1:]
	}
	whole, fraction, _ := strings.Cut(text, ".")
	grouped := groupIndian(whole)
	if a.Currency == PHP {
		grouped = groupThousands(whole)
	}
	if fraction == "" {
		return sign + a.Currency.Symbol() + grouped
	}
	return sign + a.Currency.Symbol() + grouped + "." + fraction
}

// groupIndian puts the last three digits together and then every two — the
// lakh and crore grouping an Indian operator expects to read.
func groupIndian(whole string) string {
	if len(whole) <= 3 {
		return whole
	}
	head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

func groupThousands(whole string) string {
	if len(whole) <= 3 {
		return whole
	}
	var parts []string
	for len(whole) > 3 {
		parts = append([]string{whole[len(whole)-3:]}, parts...)
		whole = whole[:len(whole)-3]
	}
	return whole + "," + strings.Join(parts, ",")
}

// Add returns the sum. Adding across currencies is a programming mistake
// rather than a user one, so it reports an error the caller must handle.
func (a Amount) Add(b Amount) (Amount, error) {
	if a.Currency != b.Currency {
		return Amount{}, fmt.Errorf("cannot add %s to %s", b.Currency, a.Currency)
	}
	return Amount{Minor: a.Minor + b.Minor, Currency: a.Currency}, nil
}

// Sub returns the difference.
func (a Amount) Sub(b Amount) (Amount, error) {
	if a.Currency != b.Currency {
		return Amount{}, fmt.Errorf("cannot subtract %s from %s", b.Currency, a.Currency)
	}
	return Amount{Minor: a.Minor - b.Minor, Currency: a.Currency}, nil
}

// IsZero is true for nothing at all.
func (a Amount) IsZero() bool { return a.Minor == 0 }

// Positive is true for a figure above zero.
func (a Amount) Positive() bool { return a.Minor > 0 }

// Validate checks an amount that arrived from outside: a real currency, a
// figure above nothing, and inside what this tool holds.
func (a Amount) Validate() error {
	if _, err := ParseCurrency(string(a.Currency)); err != nil {
		return err
	}
	if a.Minor <= 0 {
		return errors.New("an amount has to be more than nothing")
	}
	if a.Minor > maxMinor {
		return fmt.Errorf("%s is larger than this tool will hold", a.Display())
	}
	return nil
}
