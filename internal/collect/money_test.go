package collect

import "testing"

// TestParseAmountIsExactAndNeverRounds is this tool's rounding rule, stated as
// a test. There is no rounding: a figure the currency cannot hold exactly is
// refused, because rounding it would be this tool deciding where somebody
// else's half paise went.
func TestParseAmountIsExactAndNeverRounds(t *testing.T) {
	cases := []struct {
		raw      string
		currency Currency
		minor    int64
		fails    bool
	}{
		{raw: "1234.50", currency: INR, minor: 123450},
		{raw: "1234.5", currency: INR, minor: 123450},
		{raw: "1234", currency: INR, minor: 123400},
		{raw: "1,234.50", currency: INR, minor: 123450},
		{raw: "₹1234.50", currency: INR, minor: 123450},
		{raw: " 1234.50 ", currency: INR, minor: 123450},
		{raw: "0.01", currency: INR, minor: 1},
		{raw: ".05", currency: PHP, minor: 5},
		{raw: "1250.00", currency: PHP, minor: 125000},
		{raw: "-40.25", currency: INR, minor: -4025},

		// The rounding rule: more precision than the currency has is refused.
		{raw: "100.005", currency: INR, fails: true},
		{raw: "100.999", currency: PHP, fails: true},
		{raw: "1234.567", currency: INR, fails: true},

		// Not amounts.
		{raw: "", currency: INR, fails: true},
		{raw: "abc", currency: INR, fails: true},
		{raw: "1.2.3", currency: INR, fails: true},
		{raw: "1e3", currency: INR, fails: true},
		{raw: "999999999999", currency: INR, fails: true},
		{raw: "100", currency: "USD", fails: true},
	}
	for _, c := range cases {
		got, err := ParseAmount(c.raw, c.currency)
		if c.fails {
			if err == nil {
				t.Errorf("ParseAmount(%q, %s) returned %d minor units; it should have been refused", c.raw, c.currency, got.Minor)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseAmount(%q, %s): %v", c.raw, c.currency, err)
			continue
		}
		if got.Minor != c.minor {
			t.Errorf("ParseAmount(%q, %s) = %d minor units, want %d", c.raw, c.currency, got.Minor, c.minor)
		}
		if got.Currency != c.currency {
			t.Errorf("ParseAmount(%q, %s) came back as %s", c.raw, c.currency, got.Currency)
		}
	}
}

// TestParseAmountRoundTripsThroughString: every amount that parses must print
// back as a string that parses to the same minor units. This is what makes it
// safe for the payment payload's amount field to be produced by String().
func TestParseAmountRoundTripsThroughString(t *testing.T) {
	for _, minor := range []int64{0, 1, 9, 10, 99, 100, 101, 999, 1000, 123450, 99999999} {
		for _, currency := range []Currency{INR, PHP} {
			amount := FromMinor(minor, currency)
			back, err := ParseAmount(amount.String(), currency)
			if err != nil {
				t.Fatalf("%d %s printed as %q, which will not parse: %v", minor, currency, amount.String(), err)
			}
			if back.Minor != minor {
				t.Errorf("%d %s printed as %q and parsed back as %d", minor, currency, amount.String(), back.Minor)
			}
		}
	}
}

func TestAmountStringHasTheCurrencysDecimalPlaces(t *testing.T) {
	cases := map[int64]string{
		0: "0.00", 5: "0.05", 50: "0.50", 100: "1.00", 123450: "1234.50", -4025: "-40.25",
	}
	for minor, want := range cases {
		if got := FromMinor(minor, INR).String(); got != want {
			t.Errorf("%d paise printed as %q, want %q", minor, got, want)
		}
	}
}

func TestDisplayGroupsTheWayEachMarketReads(t *testing.T) {
	cases := []struct {
		minor    int64
		currency Currency
		want     string
	}{
		{123450, INR, "₹1,234.50"},
		{1234567890, INR, "₹1,23,45,678.90"}, // lakh and crore grouping
		{1234567890, PHP, "₱12,345,678.90"},  // thousands grouping
		{5, PHP, "₱0.05"},
		{-4025, INR, "-₹40.25"},
	}
	for _, c := range cases {
		if got := FromMinor(c.minor, c.currency).Display(); got != c.want {
			t.Errorf("%d %s displayed as %q, want %q", c.minor, c.currency, got, c.want)
		}
	}
}

func TestArithmeticRefusesMixedCurrencies(t *testing.T) {
	rupees := FromMinor(1000, INR)
	pesos := FromMinor(1000, PHP)
	if _, err := rupees.Add(pesos); err == nil {
		t.Error("rupees and pesos were added together")
	}
	if _, err := rupees.Sub(pesos); err == nil {
		t.Error("pesos were subtracted from rupees")
	}
	sum, err := rupees.Add(FromMinor(500, INR))
	if err != nil {
		t.Fatal(err)
	}
	if sum.Minor != 1500 {
		t.Errorf("1000 + 500 paise = %d", sum.Minor)
	}
}

// TestSumsAreExactOverManyEntries: a hundred collections of a third of a rupee
// must come to exactly the sum of the integers, which is the point of not using
// a floating point number.
func TestSumsAreExactOverManyEntries(t *testing.T) {
	total := Zero(INR)
	for i := 0; i < 1000; i++ {
		var err error
		total, err = total.Add(FromMinor(33, INR))
		if err != nil {
			t.Fatal(err)
		}
	}
	if total.Minor != 33000 {
		t.Errorf("a thousand lots of 33 paise came to %d", total.Minor)
	}
	if got := total.Display(); got != "₹330.00" {
		t.Errorf("displayed as %q", got)
	}
}

func TestValidateRefusesNothingAndLess(t *testing.T) {
	if err := FromMinor(0, INR).Validate(); err == nil {
		t.Error("an amount of nothing was accepted")
	}
	if err := FromMinor(-1, INR).Validate(); err == nil {
		t.Error("a negative amount was accepted")
	}
	if err := FromMinor(maxMinor+1, INR).Validate(); err == nil {
		t.Error("an absurd amount was accepted")
	}
	if err := FromMinor(1, "USD").Validate(); err == nil {
		t.Error("an unknown currency was accepted")
	}
	if err := FromMinor(100, PHP).Validate(); err != nil {
		t.Errorf("a peso was refused: %v", err)
	}
}

func TestCurrencyCodesForThePayloads(t *testing.T) {
	if INR.ISONumeric() != "356" || PHP.ISONumeric() != "608" {
		t.Errorf("ISO 4217 numeric codes are %q and %q", INR.ISONumeric(), PHP.ISONumeric())
	}
	if INR.CountryCode() != "IN" || PHP.CountryCode() != "PH" {
		t.Errorf("country codes are %q and %q", INR.CountryCode(), PHP.CountryCode())
	}
	if INR.MinorName() != "paise" || PHP.MinorName() != "centavos" {
		t.Error("the minor unit names are wrong, and they are printed in the interface")
	}
}
