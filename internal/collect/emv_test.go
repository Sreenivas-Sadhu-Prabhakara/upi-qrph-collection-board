package collect

import (
	"strings"
	"testing"
)

// TestCRCAgainstThePublishedCheckValue is the independent check on the
// checksum. The value 0x29B1 for the string "123456789" is published in the CRC
// RevEng catalogue against CRC-16/IBM-3740, whose listed aliases include
// CRC-16/CCITT-FALSE. It was not computed by this code.
//
// https://reveng.sourceforge.io/crc-catalogue/16.htm
func TestCRCAgainstThePublishedCheckValue(t *testing.T) {
	if got := CRC16CCITTFalse([]byte("123456789")); got != 0x29B1 {
		t.Errorf("the catalogue's check value is 0x29B1; this implementation gives 0x%04X", got)
	}
	if got := CRCHex([]byte("123456789")); got != "29B1" {
		t.Errorf("CRCHex gave %q, want \"29B1\"", got)
	}
	// The same catalogue warns that the name CRC-CCITT customarily means the
	// reflected algorithm, CRC-16/KERMIT, whose check value is 0x2189. A code
	// built with that checksum would be rejected by every bank, so the two must
	// not be the same number here.
	if got := CRC16CCITTFalse([]byte("123456789")); got == 0x2189 {
		t.Error("this is the reflected CRC-16/KERMIT, not CRC-16/CCITT-FALSE")
	}
}

// TestCRCMatchesAnIndependentImplementation pins two values computed with the
// Python crcmod library, configured from the catalogue's parameters, over
// payloads this tool produced. They were not computed by this code.
func TestCRCMatchesAnIndependentImplementation(t *testing.T) {
	cases := map[string]string{
		"000201": "89B9",
		"00020101021228430011ph.ppmi.p2m01121234567890120208ACMESERV52047223530360854071250.005802PH5910ACME FIELD6011QUEZON CITY62360111INV202601880511INV202601880702T16304": "A6EC",
	}
	for payload, want := range cases {
		if got := CRCHex([]byte(payload)); got != want {
			t.Errorf("CRC of a %d-character payload is %q; crcmod says %q", len(payload), got, want)
		}
	}
}

// sampleQRPH is the request the exact-payload test uses.
func sampleQRPH(t *testing.T) QRPHRequest {
	t.Helper()
	amount, err := ParseAmount("1250.00", PHP)
	if err != nil {
		t.Fatal(err)
	}
	return QRPHRequest{
		AccountTemplate: "28",
		AccountObjects: []QRPHObject{
			{ID: "00", Value: "ph.ppmi.p2m"},
			{ID: "01", Value: "123456789012"},
			{ID: "02", Value: "ACMESERV"},
		},
		MerchantName: "ACME FIELD",
		MerchantCity: "QUEZON CITY",
		CategoryCode: "7223",
		Currency:     PHP,
		Amount:       amount,
		HasAmount:    true,
		BillNumber:   "INV20260188",
		ReferenceID:  "INV20260188",
		Terminal:     "T1",
	}
}

// TestQRPHPayloadIsExactlyThis pins the whole payload, so any change to the
// layout is a deliberate change to a fixture and not a silent one. The checksum
// on the end of this string was confirmed with crcmod, independently of the
// code under test.
func TestQRPHPayloadIsExactlyThis(t *testing.T) {
	const want = "00020101021228430011ph.ppmi.p2m01121234567890120208ACMESERV52047223530360854071250.005802PH5910ACME FIELD6011QUEZON CITY62360111INV202601880511INV202601880702T16304A6EC"
	got, err := BuildQRPH(sampleQRPH(t))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("payload differs\n got %s\nwant %s", got, want)
	}
}

// TestChecksumCoversItsOwnTagAndLength is the mistake that stops a code
// scanning anywhere. The four hexadecimal digits have to be the checksum of
// everything before them INCLUDING the characters "6304", so a checksum
// computed over the payload without them must come out different.
func TestChecksumCoversItsOwnTagAndLength(t *testing.T) {
	payload, err := BuildQRPH(sampleQRPH(t))
	if err != nil {
		t.Fatal(err)
	}
	body := payload[:len(payload)-4]
	if !strings.HasSuffix(body, "6304") {
		t.Fatalf("the payload does not end with the checksum object's tag and length: %q", body[len(body)-8:])
	}
	if got := CRCHex([]byte(body)); got != payload[len(payload)-4:] {
		t.Errorf("the emitted checksum %q is not the checksum of the body %q", payload[len(payload)-4:], got)
	}
	// Excluding the tag and length has to give a different answer, otherwise
	// this test proves nothing.
	if CRCHex([]byte(body[:len(body)-4])) == payload[len(payload)-4:] {
		t.Error("the checksum is the same with and without the 6304 prefix, so the coverage is not being tested")
	}
}

// TestLengthIsTwoDecimalDigits walks the length encoding across the boundary
// where a one-digit length would show up as a defect.
func TestLengthIsTwoDecimalDigits(t *testing.T) {
	for _, length := range []int{1, 9, 10, 11, 95} {
		request := sampleQRPH(t)
		request.BillNumber = strings.Repeat("X", length)
		request.ReferenceID = ""
		request.Terminal = ""
		payload, err := BuildQRPH(request)
		if err != nil {
			t.Fatalf("a bill number of %d characters was refused: %v", length, err)
		}
		marker := "01" + pad2(length) + strings.Repeat("X", length)
		if !strings.Contains(payload, marker) {
			t.Errorf("a bill number of %d characters is not encoded as %q in %s", length, marker, payload)
		}
	}
	// Ninety-five is the longest bill number that still leaves the template
	// around it inside its own two-digit length. A hundred characters cannot be
	// expressed at all and must be refused rather than truncated.
	request := sampleQRPH(t)
	request.BillNumber = strings.Repeat("X", 100)
	if _, err := BuildQRPH(request); err == nil {
		t.Error("a 100-character value was accepted; a two-digit length cannot carry it")
	}
}

func pad2(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

// TestInitiationMethodSaysWhetherThereIsAnAmount: a code with an amount in it
// and a reusable code with none are different things and the payload says which.
func TestInitiationMethodSaysWhetherThereIsAnAmount(t *testing.T) {
	dynamic, err := BuildQRPH(sampleQRPH(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dynamic, "000201010212") {
		t.Errorf("a payload with an amount should carry initiation method 12: %.20s", dynamic)
	}
	if !strings.Contains(dynamic, "54071250.00") {
		t.Errorf("the amount object is missing or wrong: %s", dynamic)
	}

	request := sampleQRPH(t)
	request.HasAmount = false
	request.Amount = Amount{}
	static, err := BuildQRPH(request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(static, "000201010211") {
		t.Errorf("a payload with no amount should carry initiation method 11: %.20s", static)
	}
	if strings.Contains(static, "5407") {
		t.Error("a payload with no amount still carries an amount object")
	}
}

func TestQRPHRefusesWhatItCannotCarry(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(*QRPHRequest)
		match string
	}{
		{"no merchant name", func(r *QRPHRequest) { r.MerchantName = "" }, "merchant name"},
		{"no merchant city", func(r *QRPHRequest) { r.MerchantCity = "" }, "merchant city"},
		{"no account objects", func(r *QRPHRequest) { r.AccountObjects = nil }, "account objects"},
		{"template below the range", func(r *QRPHRequest) { r.AccountTemplate = "01" }, "outside that range"},
		{"template above the range", func(r *QRPHRequest) { r.AccountTemplate = "52" }, "outside that range"},
		{"template not two digits", func(r *QRPHRequest) { r.AccountTemplate = "2" }, "two-digit"},
		{"unknown currency", func(r *QRPHRequest) { r.Currency = "USD" }, "not a currency"},
		{"category code the wrong length", func(r *QRPHRequest) { r.CategoryCode = "722" }, "four digits"},
		{"a non-ASCII merchant name", func(r *QRPHRequest) { r.MerchantName = "ACME FIÉLD" }, "printable ASCII"},
		{"a newline in a reference", func(r *QRPHRequest) { r.ReferenceID = "INV\n001" }, "printable ASCII"},
		{"an empty account object", func(r *QRPHRequest) { r.AccountObjects[1].Value = "" }, "has no value"},
		{"an account object identifier that is not two digits", func(r *QRPHRequest) { r.AccountObjects[0].ID = "a" }, "two-digit"},
		{"an amount in the wrong currency", func(r *QRPHRequest) { r.Amount = FromMinor(100, INR) }, "but the payload is in"},
		{"an amount of nothing", func(r *QRPHRequest) { r.Amount = FromMinor(0, PHP) }, "more than nothing"},
	}
	for _, c := range cases {
		request := sampleQRPH(t)
		c.edit(&request)
		_, err := BuildQRPH(request)
		if err == nil {
			t.Errorf("%s was accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.match) {
			t.Errorf("%s: the error does not mention %q: %v", c.name, c.match, err)
		}
	}
}

// TestCurrencyAndCountryComeFromTheCurrency confirms the peso payload carries
// 608 and PH and the rupee one 356 and IN, which are the ISO codes and not
// something the caller can set wrongly.
func TestCurrencyAndCountryComeFromTheCurrency(t *testing.T) {
	request := sampleQRPH(t)
	payload, err := BuildQRPH(request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, "5303608") || !strings.Contains(payload, "5802PH") {
		t.Errorf("the peso payload does not carry 608 and PH: %s", payload)
	}

	request.Currency = INR
	request.Amount = FromMinor(125000, INR)
	payload, err = BuildQRPH(request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, "5303356") || !strings.Contains(payload, "5802IN") {
		t.Errorf("the rupee payload does not carry 356 and IN: %s", payload)
	}
}
