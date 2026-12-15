package collect

import "fmt"

// CRC-16/CCITT-FALSE, the checksum an EMVCo-based merchant-presented QR
// payload ends with.
//
// The parameters are taken from the CRC RevEng catalogue of parametrised CRC
// algorithms, where this algorithm is catalogued as CRC-16/IBM-3740 with
// CRC-16/CCITT-FALSE and CRC-16/AUTOSAR as its listed aliases:
//
//	width=16 poly=0x1021 init=0xffff refin=false refout=false
//	xorout=0x0000 check=0x29b1 residue=0x0000 name="CRC-16/IBM-3740"
//	https://reveng.sourceforge.io/crc-catalogue/16.htm
//
// The catalogue defines check as the register contents after reading the ASCII
// string "123456789", which gives this implementation a test vector published
// by somebody other than us — see crc_test.go. That matters: a wrong CRC is not
// a cosmetic defect. A banking application validates the checksum before it
// does anything else, so a code with a bad CRC is rejected outright at the
// doorstep with the customer watching.
//
// The catalogue also warns that the name CRC-CCITT customarily refers to the
// reflected algorithm (CRC-16/KERMIT, init=0x0000, refin and refout true,
// check=0x2189). That is a different checksum and would produce a code every
// bank rejects. The two are distinguished here deliberately.
const (
	crcPoly = uint16(0x1021)
	crcInit = uint16(0xFFFF)
)

// CRC16CCITTFalse returns the checksum of data.
func CRC16CCITTFalse(data []byte) uint16 {
	register := crcInit
	for _, b := range data {
		register ^= uint16(b) << 8
		for bit := 0; bit < 8; bit++ {
			if register&0x8000 != 0 {
				register = register<<1 ^ crcPoly
			} else {
				register <<= 1
			}
		}
	}
	return register
}

// CRCHex is the checksum in the four upper-case hexadecimal characters an
// EMVCo-based payload carries it as.
func CRCHex(data []byte) string {
	return fmt.Sprintf("%04X", CRC16CCITTFalse(data))
}
