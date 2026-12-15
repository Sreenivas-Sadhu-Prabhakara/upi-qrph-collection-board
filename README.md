# UPI / QR Ph Collection Board

A free, single-binary doorstep collection register for small field-service firms in **India** and the **Philippines**. A technician finishes a job, shows the customer a QR code for that invoice, and marks it paid. The owner opens a board that says what each technician collected that day, how much was cash and how much digital, and which invoices nobody has recorded anything against.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file.

> **This tool cannot tell whether money arrived, and it never says it can.**
> It makes **no outbound network call of any kind** — no payment service provider, no webhook, no bank. A UPI application tells it nothing and a banknote tells it less. So *paid* here is always one named person's attestation, at a recorded time, against a reference they typed.
>
> **This tool creates an audit trail. It is not proof of receipt.** Nothing in the interface, the exports or the documentation ever says *payment confirmed*.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses.

## What it does

- **Draws a per-invoice payment code.** A dynamic UPI link for rupee collections, a merchant-presented QR Ph payload for peso ones, carrying that invoice's outstanding amount and reference. The QR symbol is drawn by an encoder in this repository, because there is none in the Go standard library and this tool takes no dependency outside it.
- **Records who marked an invoice paid, and on what.** Every collection carries the person's name, the time the row was appended, the day *they say* the money changed hands, how it moved, and the reference they typed. A digital collection with no reference is refused: it is the only evidence that row will ever carry.
- **Shows a daily collection board, cash against digital, per technician** — plus a fortnightly spread, so a pattern is visible rather than invisible.
- **Lists pending dues honestly**, distinguishing *nobody recorded anything* from *the customer has not paid*, because they are different facts.
- **Keeps an append-only register.** No edit path, no delete path. A correction is a new row naming the one it supersedes.

## Who it's for

Small field-service firms that collect at the doorstep: plumbers, electricians, appliance and air-conditioning repair, pest control, water purifier and inverter servicing, annual maintenance contract rounds, equipment and generator servicing. Two to twenty technicians, where the owner is also the person doing the banking.

A firm collects in one currency. UPI settles in rupees and QR Ph in pesos; the tool offers the rail that matches the firm's currency rather than pretending either crosses the other's border. The currency cannot be changed once money is on the register, so a firm working in both markets runs two data files.

## The fraud surface is the point of the tool

A technician at a doorstep can take cash and never write it down, or route a UPI payment to their own address. Neither can be prevented by software running in an office. What this tool does is make both leave a trail.

### Cash that is never recorded

Nothing prevents it. What the tool refuses to do is let the silence look like a settled account. An invoice with nothing recorded against it reads:

> Nothing has been recorded against this invoice. That is NOT the same as the customer not having paid — it may simply mean nobody wrote it down. Ask the technician before you chase the customer.

And the daily board shows cash against digital per technician, so an owner can see who is nearly always cash. The tool calls that **a pattern, not a finding**: cash is simply how a great deal of doorstep work is paid for.

### A code pointed at a technician's own account

This one is structural. **The payee belongs to the firm and is configured once, centrally, by an owner.** The request that draws a code names an invoice and a rail and nothing else:

```
GET /api/code?invoice=INV-2026-0188&rail=upi
```

There is no parameter in that request, and no field in `collect.CodeFor`, through which a payee could be supplied. Everything a customer's application would pay to is read from the firm's stored settings. `TestQRCarriesTheFirmsPayeeAndNothingElse` builds a code from an invoice whose reference and customer name are *themselves* payment addresses and checks the payload still pays the firm; `TestACollectionRequestCannotCarryAPayee` sends `pa`, `payee` and `vpa` fields to the collection endpoint and checks each is rejected outright rather than ignored.

Changing the firm's details is an owner-only path and appends a row to the register saying what it was changed from and to.

**That is accountability, not prevention.** The name on a row is declared, not authenticated — there are no passwords here. The role rules are a guard rail with a record attached. Anybody who can open the data file in a text editor can change whatever they like; what they cannot do is get this tool to do it for them.

## Three states, not two

Most collection tools have *paid* and *unpaid*, so "not marked paid" silently becomes "the customer owes us". Here an invoice is in one of:

| State | What it means |
| --- | --- |
| `nothing recorded` | The tool has been told nothing. **Not the same as unpaid.** |
| `part recorded` | Some money attested; the rest may be unpaid or may be uncollected paperwork. |
| `marked paid, unreconciled` | The whole amount attested by somebody named. Nobody has checked it against a statement or a cash count. An audit trail, not a receipt. |
| `reconciled` | An owner has since confirmed every collection against a source they named. Still an attestation — by two people rather than one. |
| `over-recorded` | More recorded than invoiced. Shown in red at the top of the dues, never clamped into looking settled. |
| `voided` | Cancelled. The row stays on the register. |

Nothing is painted green on one person's word. A pending-dues list with nothing in it says so in words, because an empty list that reads as *everybody has paid* is the most dangerous thing a tool like this can show.

## The named rules it implements

| Rule or standard | Source | Status |
| --- | --- | --- |
| QR Ph is the Philippine national QR code standard | **Bangko Sentral ng Pilipinas Circular No. 1055, Series of 2019**, "Adoption of a National Quick Response (QR) Code Standard" | **Read at bsp.gov.ph.** The tool produces the merchant-presented form. |
| The payload checksum is CRC-16/CCITT-FALSE: `width=16 poly=0x1021 init=0xffff refin=false refout=false xorout=0x0000`, published check value `0x29b1` for `123456789` | **CRC RevEng catalogue of parametrised CRC algorithms**, where it is catalogued as `CRC-16/IBM-3740` with `CRC-16/CCITT-FALSE` among its listed aliases — <https://reveng.sourceforge.io/crc-catalogue/16.htm> | **Sourced.** The published check value is asserted directly in `emv_test.go`; it was not computed by this code. |
| The checksum covers the payload *including* the checksum object's own `6304` identifier and length | — | **Implemented and tested**, with a test proving the two differ so the assertion is not vacuous. |
| `CRC-CCITT` customarily means the *reflected* algorithm (`CRC-16/KERMIT`, check `0x2189`), which is a different checksum | Same catalogue entry | **Distinguished deliberately**, and pinned by a test. A code built with the wrong one is refused by every bank. |
| QR symbol encoding: byte mode, error-correction level M, versions 1–15 | ISO/IEC 18004 | **Implemented in `internal/collect/qr`**, checked against fixtures produced by `python-qrcode`, an implementation this project did not write. |
| EMVCo merchant-presented data-object numbering | EMVCo *QR Code Specification for Payment Systems: Merchant-Presented Mode* | **NOT SOURCED — see below.** |
| UPI deep-link parameter names | NPCI *UPI Linking Specification* | **NOT SOURCED — see below.** |

### What is not sourced, and what the tool does about it

**The QR Ph data-object numbering and the UPI link parameter names used here are THIS TOOL'S OWN WORKING LAYOUT. They are not layouts we have verified against the published specifications.**

The EMVCo merchant-presented specification is behind EMVCo membership; we could not read it and would not reproduce its tag table from memory. NPCI's linking specification was not served to us at npci.org.in. The names and numbers this tool writes are widely-held conventions — but conventions we have not confirmed.

So the tool makes the unverified state structurally visible rather than a footnote:

- **Every code it draws is stamped `UNVERIFIED LAYOUT` in the interface**, until an owner scans one with a real payment application and records which application it was.
- Only then does the wording change — and it changes to *"one person's test of one code, not a certification"*, which is all it is.
- Changing a payee clears the stamp, because the old test no longer applies to the new address.

**This tool claims no banking-application compatibility it has not demonstrated, and neither should anybody reading its output. Test a code before you use one with a customer.**

Each layout lives in exactly one file — `internal/collect/emv.go` for QR Ph, `internal/collect/upi.go` for UPI — with its provenance written at the top. Neither invents a tag, a parameter, a limit or a fee. Where a field could not be attributed, it is omitted: there is no signature parameter in the UPI link, no mode and no organisation identifier. The merchant account objects a QR Ph payload carries are not shipped at all — the operator types in exactly what their acquiring bank gave them, because this tool has no published list and will not invent one.

**No rates, fees, limits or thresholds appear anywhere in this tool.** No transaction limit, no merchant discount rate, no settlement timing, no fee table. We could not state any of them with confidence, and a wrong one would be worse than none.

## The register is append-only

There is no method anywhere in the code that edits an entry or removes one, and none that lets a caller set the recording time. A mistake is corrected by appending a **reversal** that names the row it supersedes and says why; both rows stay in the file and both are shown. An invoice raised in error is **voided** the same way, and only after any collection against it has been reversed, so money never disappears with an invoice.

Two instants are kept strictly apart and both are shown:

- **Recorded at** — this machine's clock when the row was appended. Nobody supplies it; a request that tries to is overwritten.
- **Said to have changed hands on** — the day the person recording *claims* the money moved. Their assertion, not the tool's observation.

A Saturday collection typed in on Monday belongs to Saturday's board, and the row still shows it was typed on Monday, so a late entry is visible as one.

**Not tamper-evident.** The register carries no hash chain and no signatures, so those words do not appear in it. Append-only is a property of this tool's code, not of the file on disk.

## Every figure says where it came from

No total is stored. Each one is recomputed by replaying the register and carries the line that says so:

```
₹850.50 invoiced, ₹400.00 marked paid across 1 live collection(s), ₹400.00
reconciled, ₹450.50 outstanding — replayed from register row(s) #3, #5, #7.
Nothing on this line is stored; it is recomputed from the rows each time.
```

## Money

Every amount is an **integer count of minor units** — paise for the rupee, centavos for the peso — with the currency stored alongside it, and never a binary floating point number. The unit is explicit in the data model and in the interface, and both columns go into every export: the integer for arithmetic, the readable string beside it.

**The rounding rule is that there is no rounding.** An amount with more decimal places than the currency has is refused with a message saying so, not quietly rounded — turning ₹100.005 into ₹100.01 is the tool deciding where somebody else's half paise went. `TestParseAmountIsExactAndNeverRounds` pins it.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o upi-qrph-collection-board .
./upi-qrph-collection-board

# or run it straight from the source directory
go run .

# choose a different port or data file
./upi-qrph-collection-board -addr 127.0.0.1:8137 -data ~/collections.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./upi-qrph-collection-board-data.json` | Path to the local data file. |

Run the tests with `go test ./...`. The gates this repository holds itself to are `gofmt -l .` empty, `go vet ./...` and `go test ./...`.

**First run.** Under *Settings & roster*: add yourself as an **owner**, add your technicians as **technicians**, set the firm's currency, and set the UPI address or QR Ph merchant identity the money is to be collected to. Until that address is set the tool will not draw a code at all — a code with nobody's address on it is worse than no code.

## Where your data is stored, and who can read it

In the single JSON file named by `-data`, printed when the tool starts and shown in the interface. It holds **your customers' names, your invoice references, your technicians' names and whatever payment references they typed in** — personal data, all of it, belonging to the people it names.

It is written with owner-only permissions (`0600`) and written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. Back it up by copying that one file.

**Who can read it:** the user account that owns the file, and anybody who can run programs as that account or read that account's files — another administrator on the machine, a backup that is not itself protected, anybody who picks up an unlocked laptop. That is the whole of the access control. There are no passwords in this tool and the name on a row is declared, not authenticated.

**No export is ever named after a customer, an invoice or a payment reference.** The files are `collection-ledger.csv`, `collection-board.csv`, `collection-spread.csv` and `pending-dues.csv`, so a file sitting in a downloads folder gives nothing away to somebody walking past the screen. The contents hold your detail, because it is your data going to your own machine.

Nothing leaves your machine. The interface is embedded in the binary, the tool binds to loopback, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font, and no connection to any bank or payment system.

## Selling tickets at a gate is a different tool's job

A small museum, heritage home or viewpoint selling timed-entry tickets has the same payment constraint — no way to verify that money arrived — and an entirely different shape: capacity caps per slot, a gate scan, no invoice and no technician. A companion tool in this catalogue does that one, rather than this one growing into it.

<https://sreenivas-sadhu-prabhakara.github.io/timed-entry-ticketing-small-attractions/>

## Scope and accuracy — what it does NOT do

- **It does not verify payment, and there is no path to it here.** No payment service provider integration, no webhook, no bank connection. Every state it reports is an attestation by a named person.
- **It does not authenticate anybody.** The name on a row is picked from a roster, not proved. The role rules — only an owner changes the payee, reconciles or voids — are a guard rail with a record attached, not access control.
- **It is not tamper-evident.** No hash chain, no signatures. Anybody with write access to the data file can rewrite history.
- **It does not ship the QR Ph merchant account objects**, because which objects a scheme expects and what they contain is assigned per acquiring bank and we have no published list.
- **It ships no rate, fee, limit or threshold**, for the same reason.
- **The fifty-character cap on a UPI note is this tool's own**, chosen to be short and predictable, not a published boundary.
- **QR symbols go to version 15 only.** A payload that does not fit reports that it does not fit; it is never truncated, because a code that scans and pays the wrong amount is the worst outcome available here.
- **One currency per data file.** The currency cannot change once any amount is on the register.
- **It is not an invoice book.** It records collections against invoices you raised elsewhere, and issues no statutory receipt — no GST invoice, no BIR official receipt.
- **It cannot sync between devices**, because it has no server. One machine, one file.

**This is a record of what people said, not a record of what happened.** Confirm every collection against your own bank statement and your own cash count before you treat it as money you have. The tool is there to tell you whose account to ask about.

MIT licensed.
