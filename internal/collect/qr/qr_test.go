package qr

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestCodewordGeometry is the check that catches a typo in the version tables.
//
// The number of module positions a symbol leaves free, after every finder,
// timing, alignment, format and version module is drawn, is fixed by the
// geometry alone. It must equal eight bits per codeword plus the version's
// remainder bits. A single wrong number in levelMBlocks or in
// alignmentCentreTable breaks this for that version, and the tables are the
// part of a QR encoder most likely to be transcribed wrongly.
func TestCodewordGeometry(t *testing.T) {
	for version := 1; version <= MaxVersion; version++ {
		size := 4*version + 17
		code := &Code{Version: version, Size: size}
		code.Modules = make([][]bool, size)
		functions := make([][]bool, size)
		for i := range code.Modules {
			code.Modules[i] = make([]bool, size)
			functions[i] = make([]bool, size)
		}
		code.drawFunctionPatterns(functions)

		free := 0
		for _, row := range functions {
			for _, isFunction := range row {
				if !isFunction {
					free++
				}
			}
		}
		want := 8*totalCodewords(version) + remainderBits(version)
		if free != want {
			t.Errorf("version %d leaves %d free modules but its tables say %d codewords plus %d remainder bits = %d",
				version, free, totalCodewords(version), remainderBits(version), want)
		}
	}
}

// TestAgainstIndependentEncoder compares whole symbols against fixtures made by
// python-qrcode, a library this project does not use and did not write. Each
// fixture fixes one payload at one mask, so a mismatch is a mistake in the
// encoding rather than a difference in how a mask gets chosen. Regenerate the
// fixtures with testdata/gen_golden.py.
func TestAgainstIndependentEncoder(t *testing.T) {
	payloads := map[int][]byte{}
	for _, payload := range goldenPayloads {
		payloads[len(payload)] = []byte(payload)
	}

	file, err := os.Open("testdata/golden.txt")
	if err != nil {
		t.Fatalf("the golden fixtures are missing: %v", err)
	}
	defer file.Close()

	checked := 0
	versions := map[int]bool{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 4 {
			t.Fatalf("fixture %q is not four fields", line)
		}
		wantVersion := mustInt(t, parts[0])
		mask := mustInt(t, parts[1])
		length := mustInt(t, parts[2])
		wantDigest := parts[3]

		payload, found := payloads[length]
		if !found {
			t.Fatalf("no payload of %d bytes in goldenPayloads; the fixtures and the test have drifted apart", length)
		}
		code, err := EncodeWithMask(payload, mask)
		if err != nil {
			t.Fatalf("encoding %d bytes at mask %d: %v", length, mask, err)
		}
		if code.Version != wantVersion {
			t.Errorf("a %d-byte payload went into version %d; python-qrcode put it in version %d", length, code.Version, wantVersion)
			continue
		}
		digest := sha256.Sum256([]byte(strings.Join(code.Rows(), "\n")))
		if got := hex.EncodeToString(digest[:]); got != wantDigest {
			t.Errorf("version %d mask %d (%d bytes): symbol differs from python-qrcode's\n got %s\nwant %s",
				wantVersion, mask, length, got, wantDigest)
		}
		versions[wantVersion] = true
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("only %d fixtures were checked; the golden file looks truncated", checked)
	}
	// The fixtures have to span the structural boundaries: version 7 is where
	// the version information blocks appear, and version 8 is where a version
	// first has two groups of differently-sized blocks.
	for _, needed := range []int{1, 7, 8, 15} {
		if !versions[needed] {
			t.Errorf("no fixture covers version %d", needed)
		}
	}
}

// goldenPayloads are the payloads the fixtures were made from, keyed in the
// test by their length. They are two real payment payloads and a ladder of
// lengths that walks up the versions.
var goldenPayloads = []string{
	"upi://pay?am=1200.00&cu=INR&pa=acme.svc@okaxis&pn=ACME",
	"00020101021228570011ph.ppmi.p2m01121234567890120208ACMESERV5204722153036085802PH5909ACME FIELD6011QUEZON CITY6304",
	"upi://pay?am=18450.50&cu=INR&mc=7623&pa=acmefieldservices.pay@hdfcbank&pn=ACME FIELD SERVICES&tn=Invoice INV-2026-0188&tr=INV20260188",
	"A",
	strings.Repeat("0123456789", 3),
	strings.Repeat("0123456789", 7),
	strings.Repeat("0123456789", 12),
	strings.Repeat("0123456789", 15),
	strings.Repeat("0123456789", 21),
	strings.Repeat("0123456789", 28),
	strings.Repeat("0123456789", 36),
	strings.Repeat("0123456789", 41),
}

func mustInt(t *testing.T, raw string) int {
	t.Helper()
	n, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("%q is not a number: %v", raw, err)
	}
	return n
}

// TestChosenMaskHasTheLowestPenalty confirms the mask selection does what the
// standard asks, rather than picking the first that works.
func TestChosenMaskHasTheLowestPenalty(t *testing.T) {
	payload := []byte("upi://pay?am=1200.00&cu=INR&pa=acme.svc@okaxis&pn=ACME")
	chosen, err := Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	best := chosen.penalty()
	for mask := 0; mask < 8; mask++ {
		candidate, err := EncodeWithMask(payload, mask)
		if err != nil {
			t.Fatal(err)
		}
		if score := candidate.penalty(); score < best {
			t.Errorf("mask %d scores %d, better than the chosen mask %d at %d", mask, score, chosen.Mask, best)
		}
	}
}

// TestEncodeIsDeterministic keeps the same payload producing the same symbol,
// which matters because a technician comparing a printed code with one on a
// screen should see the same picture.
func TestEncodeIsDeterministic(t *testing.T) {
	payload := []byte("00020101021228570011ph.ppmi.p2m0112123456789012")
	first, err := Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(first.Rows(), "") != strings.Join(second.Rows(), "") || first.Mask != second.Mask {
		t.Fatal("the same payload produced two different symbols")
	}
}

// TestPayloadTooLongIsLoud: a payload that will not fit must say so. Returning
// a truncated symbol would hand a technician a code that scans and pays the
// wrong amount.
func TestPayloadTooLongIsLoud(t *testing.T) {
	_, err := Encode([]byte(strings.Repeat("x", 500)))
	if err == nil {
		t.Fatal("a 500-byte payload was encoded; version 15 at level M cannot hold it")
	}
	if !strings.Contains(err.Error(), "does not fit") {
		t.Errorf("the error does not say the payload does not fit: %v", err)
	}
	if _, err := Encode(nil); err == nil {
		t.Fatal("an empty payload was encoded")
	}
}

// TestSVGCarriesAQuietZone: a code drawn flush to its edge is read unreliably.
func TestSVGCarriesAQuietZone(t *testing.T) {
	code, err := Encode([]byte("A"))
	if err != nil {
		t.Fatal(err)
	}
	svg := code.SVG("test & <code>")
	span := code.Size + 2*QuietZone
	if !strings.Contains(svg, `viewBox="0 0 `+strconv.Itoa(span)+" "+strconv.Itoa(span)+`"`) {
		t.Errorf("the SVG viewBox does not include the four-module quiet zone: %.120s", svg)
	}
	if strings.Contains(svg, "style=") {
		t.Error("the SVG carries a style attribute, which the page's content security policy forbids")
	}
	if !strings.Contains(svg, "test &amp; &lt;code&gt;") {
		t.Error("the label was not escaped into the SVG")
	}
}

// TestGeneratorPolynomialDegrees: the Reed-Solomon generator must come out at
// the asked-for degree for every block size the tables use.
func TestGeneratorPolynomialDegrees(t *testing.T) {
	seen := map[int]bool{}
	for version := 1; version <= MaxVersion; version++ {
		seen[blockSpec(version).ecPerBlock] = true
	}
	for degree := range seen {
		generator := rsGenerator(degree)
		if len(generator) != degree {
			t.Errorf("the generator for degree %d has %d coefficients", degree, len(generator))
		}
		block := make([]byte, 16)
		for i := range block {
			block[i] = byte(i * 7)
		}
		if remainder := rsRemainder(block, generator); len(remainder) != degree {
			t.Errorf("the remainder for degree %d has %d codewords", degree, len(remainder))
		}
	}
}
