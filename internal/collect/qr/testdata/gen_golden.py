"""Produce the golden QR fixtures from python-qrcode, an implementation we did not write.

Run from the repository root with (python-qrcode installed):
  python3 internal/collect/qr/testdata/gen_golden.py > internal/collect/qr/testdata/golden.txt
"""
import hashlib
import sys

import qrcode
from qrcode.util import QRData, MODE_8BIT_BYTE

PAYLOADS = [
    "upi://pay?am=1200.00&cu=INR&pa=acme.svc@okaxis&pn=ACME",
    "00020101021228570011ph.ppmi.p2m01121234567890120208ACMESERV5204722153036085802PH5909ACME FIELD6011QUEZON CITY6304",
    "upi://pay?am=18450.50&cu=INR&mc=7623&pa=acmefieldservices.pay@hdfcbank&pn=ACME FIELD SERVICES&tn=Invoice INV-2026-0188&tr=INV20260188",
    "A",
    "0123456789" * 3,
    "0123456789" * 7,
    "0123456789" * 12,
    "0123456789" * 15,
    "0123456789" * 21,
    "0123456789" * 28,
    "0123456789" * 36,
    "0123456789" * 41,
]


def symbol(data, mask):
    code = qrcode.QRCode(error_correction=qrcode.constants.ERROR_CORRECT_M,
                         box_size=1, border=0, mask_pattern=mask)
    code.add_data(QRData(data, mode=MODE_8BIT_BYTE))
    code.make(fit=True)
    rows = ["".join("1" if cell else "0" for cell in row) for row in code.get_matrix()]
    return code.version, rows


print("# QR fixtures produced by python-qrcode %s, an implementation this project did not" % "8.2")
print("# write and does not depend on. Error-correction level M, byte mode, mask forced,")
print("# so a mismatch is a fault in the encoding and not a difference in mask selection.")
print("#")
print("# Each line: version|mask|payload-length|sha256 of the symbol rows joined with")
print("# newlines, a row being one character per module, '1' dark, '0' light, no quiet zone.")
print("#")
print("# We also compared against segno 1.6.6. It agrees on every module except the pad")
print("# codewords: segno emits an extra 0x00 codeword after the terminator before the")
print("# 11101100 / 00010001 pad sequence begins. Both symbols decode to the same text, but")
print("# this encoder follows the pad sequence as python-qrcode does. Noted so that whoever")
print("# regenerates these fixtures with segno one day knows why they will not match.")
print("#")
print("# Regenerate with testdata/gen_golden.py; see golden fixture use in qr_test.go.")
for payload in PAYLOADS:
    data = payload.encode("ascii")
    for mask in range(8):
        version, rows = symbol(data, mask)
        if version > 15:
            print("payload of %d bytes needs version %s" % (len(data), version), file=sys.stderr)
            continue
        digest = hashlib.sha256("\n".join(rows).encode("ascii")).hexdigest()
        print("%d|%d|%d|%s" % (version, mask, len(data), digest))

version, rows = symbol(b"A", 0)
print("# the whole of the version %d mask 0 symbol for the payload 'A', for a human to look at:" % version)
for row in rows:
    print("# " + row)
