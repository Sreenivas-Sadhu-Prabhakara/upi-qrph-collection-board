package collect

import (
	"net/url"
	"strings"
	"testing"
)

func sampleUPI(t *testing.T) UPIRequest {
	t.Helper()
	amount, err := ParseAmount("18450.50", INR)
	if err != nil {
		t.Fatal(err)
	}
	return UPIRequest{
		PayeeVPA:  "acmefield.pay@hdfcbank",
		PayeeName: "ACME FIELD SERVICES",
		Amount:    amount,
		HasAmount: true,
		Note:      "Invoice INV-2026-0188",
		Reference: "INV20260188",
	}
}

func TestUPILinkIsExactlyThis(t *testing.T) {
	const want = "upi://pay?am=18450.50&cu=INR&pa=acmefield.pay%40hdfcbank&pn=ACME+FIELD+SERVICES&tn=Invoice+INV-2026-0188&tr=INV20260188"
	got, err := BuildUPI(sampleUPI(t))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("link differs\n got %s\nwant %s", got, want)
	}
}

// TestUPILinkParsesBackToTheFieldsItWasGiven: the link is read by somebody
// else's application, so it has to come apart the way it went together.
func TestUPILinkParsesBackToTheFieldsItWasGiven(t *testing.T) {
	request := sampleUPI(t)
	link, err := BuildUPI(request)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("the link this tool built does not parse: %v", err)
	}
	if parsed.Scheme != "upi" || parsed.Host != "pay" {
		t.Errorf("scheme and host are %q and %q", parsed.Scheme, parsed.Host)
	}
	values := parsed.Query()
	for param, want := range map[string]string{
		"pa": request.PayeeVPA,
		"pn": request.PayeeName,
		"am": "18450.50",
		"cu": "INR",
		"tn": request.Note,
		"tr": request.Reference,
	} {
		if got := values.Get(param); got != want {
			t.Errorf("%s came back as %q, want %q", param, got, want)
		}
	}
}

// TestANoteCannotInjectAPayee is the attack that matters: if the note were
// pasted into the query without encoding, somebody could type a note that adds
// a second payee parameter and redirect the money. Percent-encoding stops it,
// and the parsed payee must still be the firm's.
func TestANoteCannotInjectAPayee(t *testing.T) {
	request := sampleUPI(t)
	request.Note = "pay&pa=thief@upi"
	request.Reference = "X&pn=Thief"
	link, err := BuildUPI(request)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	values := parsed.Query()
	if got := values.Get("pa"); got != request.PayeeVPA {
		t.Errorf("the payee was changed to %q by a note", got)
	}
	if got := values["pa"]; len(got) != 1 {
		t.Errorf("the link carries %d payee parameters", len(got))
	}
	if got := values.Get("pn"); got != request.PayeeName {
		t.Errorf("the payee name was changed to %q", got)
	}
	if strings.Contains(link, "&pa=thief@upi") {
		t.Errorf("the note went into the link unencoded: %s", link)
	}
}

func TestUPIRefusesWhatItCannotSend(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(*UPIRequest)
		match string
	}{
		{"an empty address", func(r *UPIRequest) { r.PayeeVPA = "" }, "virtual payment address"},
		{"an address with no handle", func(r *UPIRequest) { r.PayeeVPA = "acmefield.pay" }, "virtual payment address"},
		{"an address with a space", func(r *UPIRequest) { r.PayeeVPA = "acme field@hdfcbank" }, "virtual payment address"},
		{"an address with two at signs", func(r *UPIRequest) { r.PayeeVPA = "a@b@c" }, "virtual payment address"},
		{"no payee name", func(r *UPIRequest) { r.PayeeName = "" }, "payee name"},
		{"a peso amount", func(r *UPIRequest) { r.Amount = FromMinor(100, PHP) }, "settles in Indian rupees"},
		{"an amount of nothing", func(r *UPIRequest) { r.Amount = FromMinor(0, INR) }, "more than nothing"},
		{"a note that is too long", func(r *UPIRequest) { r.Note = strings.Repeat("x", 51) }, "this tool keeps it to"},
		{"a category code of the wrong length", func(r *UPIRequest) { r.CategoryCode = "76" }, "four digits"},
	}
	for _, c := range cases {
		request := sampleUPI(t)
		c.edit(&request)
		_, err := BuildUPI(request)
		if err == nil {
			t.Errorf("%s was accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.match) {
			t.Errorf("%s: the error does not mention %q: %v", c.name, c.match, err)
		}
	}
}

// TestAStaticLinkCarriesNoAmount: a code with no amount on it is a different
// thing from a code with an amount of nothing.
func TestAStaticLinkCarriesNoAmount(t *testing.T) {
	request := sampleUPI(t)
	request.HasAmount = false
	link, err := BuildUPI(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(link, "am=") {
		t.Errorf("a link with no amount carries an amount parameter: %s", link)
	}
	if !strings.Contains(link, "cu=INR") {
		t.Errorf("the currency is missing: %s", link)
	}
}
