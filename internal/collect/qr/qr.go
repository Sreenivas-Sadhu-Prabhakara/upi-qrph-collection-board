// Package qr draws a QR Code symbol for a payment payload.
//
// It implements the subset of ISO/IEC 18004 a payment code needs: byte mode,
// error-correction level M, versions 1 to 15. That covers every UPI link and
// QR Ph payload this tool produces, and a payload that does not fit reports
// that it does not fit rather than quietly producing something smaller.
//
// There is no QR encoder in the Go standard library and this tool takes no
// dependency outside it, so the encoder is here. An encoder that is subtly
// wrong is worse than no encoder: a code with a bad mask or a bad
// error-correction block comes out looking exactly like a working one and
// fails in front of a customer. So it is checked against an independent
// implementation — see testdata/golden.txt, whose fixtures were produced by
// python-qrcode and not by this code, and the geometry self-check in
// qr_test.go that no typo in the version tables survives.
package qr

import (
	"errors"
	"fmt"
)

// Code is a finished symbol.
type Code struct {
	// Version is 1 to 15; the symbol is 4*Version+17 modules on a side.
	Version int
	// Mask is which of the eight mask patterns was applied.
	Mask int
	// Size is the side length in modules, excluding the quiet zone.
	Size int
	// Modules is the symbol, indexed [row][column]; true is dark.
	Modules [][]bool
}

// MaxVersion is the largest symbol this encoder builds.
const MaxVersion = 15

// Encode builds the smallest symbol that holds data, choosing the mask with
// the lowest penalty score as ISO/IEC 18004 requires.
func Encode(data []byte) (*Code, error) {
	return encode(data, -1)
}

// EncodeWithMask builds the smallest symbol that holds data using a chosen
// mask. It exists so the encoder can be compared against an independent
// implementation mask by mask, which separates a mistake in the encoding from
// a difference in how a mask gets picked.
func EncodeWithMask(data []byte, mask int) (*Code, error) {
	if mask < 0 || mask > 7 {
		return nil, fmt.Errorf("mask %d is not one of the eight patterns", mask)
	}
	return encode(data, mask)
}

func encode(data []byte, forceMask int) (*Code, error) {
	if len(data) == 0 {
		return nil, errors.New("there is nothing to encode")
	}
	version, err := smallestVersion(len(data))
	if err != nil {
		return nil, err
	}

	codewords := interleave(version, buildCodewords(version, data))
	code := &Code{Version: version, Size: 4*version + 17}
	code.Modules = make([][]bool, code.Size)
	functions := make([][]bool, code.Size)
	for i := range code.Modules {
		code.Modules[i] = make([]bool, code.Size)
		functions[i] = make([]bool, code.Size)
	}

	code.drawFunctionPatterns(functions)
	code.drawCodewords(functions, codewords)

	best, bestScore := forceMask, -1
	if forceMask < 0 {
		for mask := 0; mask < 8; mask++ {
			code.applyMask(functions, mask)
			code.drawFormatBits(functions, mask)
			score := code.penalty()
			if bestScore < 0 || score < bestScore {
				best, bestScore = mask, score
			}
			code.applyMask(functions, mask) // XOR again to undo
		}
	}
	code.applyMask(functions, best)
	code.drawFormatBits(functions, best)
	code.Mask = best
	return code, nil
}

// smallestVersion picks the first version whose level-M data capacity holds the
// mode indicator, the character count and the bytes themselves.
func smallestVersion(length int) (int, error) {
	for version := 1; version <= MaxVersion; version++ {
		bits := 4 + charCountBits(version) + 8*length
		if bits <= 8*dataCodewords(version) {
			return version, nil
		}
	}
	return 0, fmt.Errorf("a payload of %d bytes does not fit in a version %d symbol at error-correction level M, which is the largest this tool draws; shorten the reference or the note",
		length, MaxVersion)
}

// charCountBits is the width of the character count field in byte mode: eight
// bits up to version 9, sixteen from version 10.
func charCountBits(version int) int {
	if version <= 9 {
		return 8
	}
	return 16
}

// buildCodewords turns the payload into the version's full complement of data
// codewords: mode, count, data, terminator, byte padding, then the alternating
// pad bytes.
func buildCodewords(version int, data []byte) []byte {
	var bits bitBuffer
	bits.append(0b0100, 4) // byte mode
	bits.append(uint32(len(data)), charCountBits(version))
	for _, b := range data {
		bits.append(uint32(b), 8)
	}

	capacity := 8 * dataCodewords(version)
	terminator := 4
	if remaining := capacity - bits.length; remaining < terminator {
		terminator = remaining
	}
	bits.append(0, terminator)
	bits.append(0, (8-bits.length%8)%8)

	out := bits.bytes()
	for i := 0; len(out) < dataCodewords(version); i++ {
		if i%2 == 0 {
			out = append(out, 0xEC)
		} else {
			out = append(out, 0x11)
		}
	}
	return out
}

// interleave splits the data codewords into the version's blocks, computes the
// error-correction codewords for each, and interleaves them in the order the
// symbol carries them.
func interleave(version int, data []byte) []byte {
	spec := blockSpec(version)
	generator := rsGenerator(spec.ecPerBlock)

	blocks := make([][]byte, 0, spec.blocks1+spec.blocks2)
	ecBlocks := make([][]byte, 0, spec.blocks1+spec.blocks2)
	at := 0
	for i := 0; i < spec.blocks1+spec.blocks2; i++ {
		size := spec.data1
		if i >= spec.blocks1 {
			size = spec.data2
		}
		block := data[at : at+size]
		at += size
		blocks = append(blocks, block)
		ecBlocks = append(ecBlocks, rsRemainder(block, generator))
	}

	longest := spec.data1
	if spec.data2 > longest {
		longest = spec.data2
	}
	out := make([]byte, 0, len(data)+spec.ecPerBlock*len(blocks))
	for i := 0; i < longest; i++ {
		for _, block := range blocks {
			if i < len(block) {
				out = append(out, block[i])
			}
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for _, block := range ecBlocks {
			out = append(out, block[i])
		}
	}
	return out
}

// ---------- the symbol ----------

func (c *Code) set(functions [][]bool, row, col int, dark bool) {
	c.Modules[row][col] = dark
	functions[row][col] = true
}

func (c *Code) drawFunctionPatterns(functions [][]bool) {
	size := c.Size

	// Timing patterns down the seventh row and column.
	for i := 0; i < size; i++ {
		c.set(functions, 6, i, i%2 == 0)
		c.set(functions, i, 6, i%2 == 0)
	}

	// The three finder patterns, with their separators.
	c.drawFinder(functions, 3, 3)
	c.drawFinder(functions, 3, size-4)
	c.drawFinder(functions, size-4, 3)

	// Alignment patterns, skipping the three that would sit on a finder.
	centres := alignmentCentres(c.Version)
	for i, row := range centres {
		for j, col := range centres {
			if (i == 0 && j == 0) || (i == 0 && j == len(centres)-1) || (i == len(centres)-1 && j == 0) {
				continue
			}
			c.drawAlignment(functions, row, col)
		}
	}

	// Reserve the format and version areas; the bits go in later.
	c.drawFormatBits(functions, 0)
	c.drawVersionBits(functions)
}

func (c *Code) drawFinder(functions [][]bool, centreRow, centreCol int) {
	for dr := -4; dr <= 4; dr++ {
		for dc := -4; dc <= 4; dc++ {
			row, col := centreRow+dr, centreCol+dc
			if row < 0 || row >= c.Size || col < 0 || col >= c.Size {
				continue
			}
			distance := max(abs(dr), abs(dc))
			c.set(functions, row, col, distance != 2 && distance != 4)
		}
	}
}

func (c *Code) drawAlignment(functions [][]bool, centreRow, centreCol int) {
	for dr := -2; dr <= 2; dr++ {
		for dc := -2; dc <= 2; dc++ {
			c.set(functions, centreRow+dr, centreCol+dc, max(abs(dr), abs(dc)) != 1)
		}
	}
}

// drawFormatBits writes the fifteen format bits — error-correction level and
// mask, with their BCH(15,5) check bits — in both of the places the symbol
// carries them.
func (c *Code) drawFormatBits(functions [][]bool, mask int) {
	// Level M is 00. The remainder is BCH with generator 0x537, and the whole
	// is XORed with 0x5412 so an all-zero format is never a valid one.
	data := 0b00<<3 | mask
	remainder := data
	for i := 0; i < 10; i++ {
		remainder = (remainder << 1) ^ ((remainder >> 9) * 0x537)
	}
	bits := ((data << 10) | remainder) ^ 0x5412

	size := c.Size
	for i := 0; i <= 5; i++ {
		c.set(functions, i, 8, bit(bits, i))
	}
	c.set(functions, 7, 8, bit(bits, 6))
	c.set(functions, 8, 8, bit(bits, 7))
	c.set(functions, 8, 7, bit(bits, 8))
	for i := 9; i < 15; i++ {
		c.set(functions, 8, 14-i, bit(bits, i))
	}
	for i := 0; i < 8; i++ {
		c.set(functions, 8, size-1-i, bit(bits, i))
	}
	for i := 8; i < 15; i++ {
		c.set(functions, size-15+i, 8, bit(bits, i))
	}
	c.set(functions, size-8, 8, true) // the module that is always dark
}

// drawVersionBits writes the eighteen version bits, which versions 7 and above
// carry twice.
func (c *Code) drawVersionBits(functions [][]bool) {
	if c.Version < 7 {
		return
	}
	remainder := c.Version
	for i := 0; i < 12; i++ {
		remainder = (remainder << 1) ^ ((remainder >> 11) * 0x1F25)
	}
	bits := c.Version<<12 | remainder
	for i := 0; i < 18; i++ {
		dark := bit(bits, i)
		a := c.Size - 11 + i%3
		b := i / 3
		c.set(functions, b, a, dark)
		c.set(functions, a, b, dark)
	}
}

// drawCodewords lays the codewords into the symbol, two columns at a time from
// the right, skipping the timing column and every function module.
func (c *Code) drawCodewords(functions [][]bool, codewords []byte) {
	at := 0
	for right := c.Size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < c.Size; vert++ {
			for j := 0; j < 2; j++ {
				col := right - j
				upward := (right+1)&2 == 0
				row := vert
				if upward {
					row = c.Size - 1 - vert
				}
				if !functions[row][col] && at < len(codewords)*8 {
					c.Modules[row][col] = bit(int(codewords[at>>3]), 7-(at&7))
					at++
				}
			}
		}
	}
}

// applyMask XORs a mask pattern over every module that is not a function
// module. Applying it twice undoes it, which is how the eight candidates are
// scored in turn.
func (c *Code) applyMask(functions [][]bool, mask int) {
	for row := 0; row < c.Size; row++ {
		for col := 0; col < c.Size; col++ {
			if functions[row][col] {
				continue
			}
			var invert bool
			switch mask {
			case 0:
				invert = (row+col)%2 == 0
			case 1:
				invert = row%2 == 0
			case 2:
				invert = col%3 == 0
			case 3:
				invert = (row+col)%3 == 0
			case 4:
				invert = (row/2+col/3)%2 == 0
			case 5:
				invert = row*col%2+row*col%3 == 0
			case 6:
				invert = (row*col%2+row*col%3)%2 == 0
			case 7:
				invert = ((row+col)%2+row*col%3)%2 == 0
			}
			c.Modules[row][col] = c.Modules[row][col] != invert
		}
	}
}

// ---------- mask scoring ----------

const (
	penaltyRun     = 3  // five in a row, plus one for each beyond
	penaltyBlock   = 3  // a two-by-two block of one colour
	penaltyFinder  = 40 // a run that looks like a finder pattern
	penaltyBalance = 10 // every five per cent away from half dark
)

func (c *Code) penalty() int {
	size := c.Size
	result := 0

	for row := 0; row < size; row++ {
		runColour := false
		runLength := 0
		history := [7]int{}
		for col := 0; col < size; col++ {
			if c.Modules[row][col] == runColour {
				runLength++
				if runLength == 5 {
					result += penaltyRun
				} else if runLength > 5 {
					result++
				}
				continue
			}
			c.addRunHistory(runLength, &history)
			if !runColour {
				result += countFinderPatterns(&history) * penaltyFinder
			}
			runColour = c.Modules[row][col]
			runLength = 1
		}
		result += c.terminateRun(runColour, runLength, &history) * penaltyFinder
	}

	for col := 0; col < size; col++ {
		runColour := false
		runLength := 0
		history := [7]int{}
		for row := 0; row < size; row++ {
			if c.Modules[row][col] == runColour {
				runLength++
				if runLength == 5 {
					result += penaltyRun
				} else if runLength > 5 {
					result++
				}
				continue
			}
			c.addRunHistory(runLength, &history)
			if !runColour {
				result += countFinderPatterns(&history) * penaltyFinder
			}
			runColour = c.Modules[row][col]
			runLength = 1
		}
		result += c.terminateRun(runColour, runLength, &history) * penaltyFinder
	}

	for row := 0; row < size-1; row++ {
		for col := 0; col < size-1; col++ {
			colour := c.Modules[row][col]
			if colour == c.Modules[row][col+1] && colour == c.Modules[row+1][col] && colour == c.Modules[row+1][col+1] {
				result += penaltyBlock
			}
		}
	}

	dark := 0
	for _, row := range c.Modules {
		for _, module := range row {
			if module {
				dark++
			}
		}
	}
	total := size * size
	// How many whole five-per-cent steps the dark proportion is away from a
	// half, which is what the standard penalises.
	steps := (abs(dark*20-total*10)+total-1)/total - 1
	return result + steps*penaltyBalance
}

// addRunHistory pushes a run length onto the seven-deep history the finder
// rule reads, adding the light quiet zone to the first run.
func (c *Code) addRunHistory(runLength int, history *[7]int) {
	if history[0] == 0 {
		runLength += c.Size
	}
	copy(history[1:], history[:6])
	history[0] = runLength
}

// terminateRun closes the final run of a line, adding the light quiet zone on
// that side, and scores it.
func (c *Code) terminateRun(runColour bool, runLength int, history *[7]int) int {
	if runColour {
		c.addRunHistory(runLength, history)
		runLength = 0
	}
	runLength += c.Size
	c.addRunHistory(runLength, history)
	return countFinderPatterns(history)
}

// countFinderPatterns looks for the 1:1:3:1:1 ratio with four light modules on
// one side — the pattern a reader could mistake for a finder.
func countFinderPatterns(history *[7]int) int {
	n := history[1]
	core := n > 0 && history[2] == n && history[3] == n*3 && history[4] == n && history[5] == n
	count := 0
	if core && history[0] >= n*4 && history[6] >= n {
		count++
	}
	if core && history[6] >= n*4 && history[0] >= n {
		count++
	}
	return count
}

// ---------- bits ----------

type bitBuffer struct {
	data   []byte
	length int
}

func (b *bitBuffer) append(value uint32, width int) {
	for i := width - 1; i >= 0; i-- {
		if b.length%8 == 0 {
			b.data = append(b.data, 0)
		}
		if value>>uint(i)&1 == 1 {
			b.data[b.length/8] |= 1 << uint(7-b.length%8)
		}
		b.length++
	}
}

func (b *bitBuffer) bytes() []byte { return b.data }

func bit(value, index int) bool { return value>>uint(index)&1 == 1 }

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
