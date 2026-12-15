package qr

// The version tables for error-correction level M, versions 1 to 15, and the
// Reed-Solomon arithmetic over GF(256) that the error-correction codewords are
// computed with.
//
// Transcribing a table like this is where a QR encoder goes wrong, so the
// numbers are checked two ways rather than trusted. TestCodewordGeometry
// confirms that every version's codeword count matches the number of module
// positions the symbol geometry actually leaves free, which no typo in the
// table survives. TestAgainstIndependentEncoder compares whole symbols against
// fixtures produced by a different implementation.

// blockLayout is how a version's data and error-correction codewords are split
// into blocks: blocks1 blocks of data1 codewords, then blocks2 of data2, each
// carrying ecPerBlock error-correction codewords.
type blockLayout struct {
	ecPerBlock int
	blocks1    int
	data1      int
	blocks2    int
	data2      int
}

// levelMBlocks is indexed by version. Index 0 is unused.
var levelMBlocks = [MaxVersion + 1]blockLayout{
	{},
	{10, 1, 16, 0, 0},
	{16, 1, 28, 0, 0},
	{26, 1, 44, 0, 0},
	{18, 2, 32, 0, 0},
	{24, 2, 43, 0, 0},
	{16, 4, 27, 0, 0},
	{18, 4, 31, 0, 0},
	{22, 2, 38, 2, 39},
	{22, 3, 36, 2, 37},
	{26, 4, 43, 1, 44},
	{30, 1, 50, 4, 51},
	{22, 6, 36, 2, 37},
	{22, 8, 37, 1, 38},
	{24, 4, 40, 5, 41},
	{24, 5, 41, 5, 42},
}

// alignmentCentreTable is the row and column coordinates of the alignment
// pattern centres, indexed by version.
var alignmentCentreTable = [MaxVersion + 1][]int{
	nil,
	{},
	{6, 18},
	{6, 22},
	{6, 26},
	{6, 30},
	{6, 34},
	{6, 22, 38},
	{6, 24, 42},
	{6, 26, 46},
	{6, 28, 50},
	{6, 30, 54},
	{6, 32, 58},
	{6, 34, 62},
	{6, 26, 46, 66},
	{6, 26, 48, 70},
}

func blockSpec(version int) blockLayout { return levelMBlocks[version] }

func alignmentCentres(version int) []int { return alignmentCentreTable[version] }

// dataCodewords is how many codewords of payload a version holds at level M.
func dataCodewords(version int) int {
	spec := levelMBlocks[version]
	return spec.blocks1*spec.data1 + spec.blocks2*spec.data2
}

// totalCodewords is data plus error correction.
func totalCodewords(version int) int {
	spec := levelMBlocks[version]
	return dataCodewords(version) + spec.ecPerBlock*(spec.blocks1+spec.blocks2)
}

// remainderBits is the handful of bits left over after the codewords in some
// versions, which are written as zeroes and ignored by a reader.
func remainderBits(version int) int {
	switch {
	case version == 1:
		return 0
	case version <= 6:
		return 7
	case version <= 13:
		return 0
	default:
		return 3
	}
}

// ---------- GF(256) ----------

// gfMultiply multiplies in the field QR Codes use: GF(2^8) modulo the
// primitive polynomial x^8 + x^4 + x^3 + x^2 + 1, which is 0x11D.
func gfMultiply(a, b byte) byte {
	product := 0
	for i := 7; i >= 0; i-- {
		product = (product << 1) ^ ((product >> 7) * 0x11D)
		product ^= int(b) >> uint(i) & 1 * int(a)
	}
	return byte(product)
}

// rsGenerator is the generator polynomial of the given degree, as coefficients
// from the highest power down, with the leading 1 left off.
func rsGenerator(degree int) []byte {
	result := make([]byte, degree)
	result[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			result[j] = gfMultiply(result[j], root)
			if j+1 < degree {
				result[j] ^= result[j+1]
			}
		}
		root = gfMultiply(root, 0x02)
	}
	return result
}

// rsRemainder is the error-correction codewords for one block: the remainder of
// the block divided by the generator polynomial.
func rsRemainder(data, generator []byte) []byte {
	result := make([]byte, len(generator))
	for _, b := range data {
		factor := b ^ result[0]
		copy(result, result[1:])
		result[len(result)-1] = 0
		for i, coefficient := range generator {
			result[i] ^= gfMultiply(coefficient, factor)
		}
	}
	return result
}
