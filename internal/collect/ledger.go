package collect

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// The collection ledger.
//
// This is a register of money a field technician says they took from a
// customer at a doorstep. It is append-only: there is no method on this type
// that edits an entry or removes one, and there is no method that sets
// RecordedAt. A mistake is corrected by appending a reversal that names the
// entry it supersedes and says why; both rows stay in the file and both are
// shown.
//
// WHAT THIS TOOL CANNOT DO, STATED ONCE AND MEANT:
//
// It cannot tell whether money arrived. It makes no outbound network call of
// any kind — no payment service provider, no webhook, no bank. A UPI
// application tells this tool nothing, and a cash note tells it even less. So
// "paid" here is never an observation. It is one person's attestation, with
// their name on it, at a recorded time, against a reference they typed.
//
// That is why no state in this file is called "confirmed" or "verified" and
// why Settlement never reads "paid" without saying who said so. The tool
// produces an audit trail, not proof of receipt. The difference is the whole
// point: an owner reading this board learns who claimed what, and can go and
// check. They do not learn that the money is in the account.
//
// The actor on every row is DECLARED, not authenticated. This is a tool running
// on one machine with no accounts and no passwords. Role rules below stop a
// technician wandering into the payee settings; they are a guard rail with a
// record attached, not access control, and the README says so.

// Role is what somebody on the roster is allowed to append.
type Role string

const (
	// RoleOwner may do everything, including changing where the money is
	// collected to and confirming a collection against a statement.
	RoleOwner Role = "owner"
	// RoleTechnician may raise invoices, record collections and reverse them.
	RoleTechnician Role = "technician"
)

// ParseRole refuses an unknown role rather than defaulting to one, because an
// unrecognised value defaulting to owner would be the whole guard rail gone.
func ParseRole(raw string) (Role, error) {
	switch Role(strings.ToLower(strings.TrimSpace(raw))) {
	case RoleOwner:
		return RoleOwner, nil
	case RoleTechnician:
		return RoleTechnician, nil
	}
	return "", fmt.Errorf("%q is not a role: use owner or technician", raw)
}

// Method is how the money was said to have moved. The board splits these three
// ways, because a doorstep collection in cash and one into the firm's own
// account carry very different risk.
type Method string

const (
	MethodCash         Method = "cash"
	MethodUPI          Method = "upi"
	MethodQRPH         Method = "qrph"
	MethodBankTransfer Method = "bank-transfer"
	MethodCheque       Method = "cheque"
	MethodOther        Method = "other"
)

// ParseMethod refuses anything not on the list. A select element whose option
// carried no explicit value would otherwise submit its own label text and land
// here as a method nobody intended; it is rejected rather than stored.
func ParseMethod(raw string) (Method, error) {
	switch Method(strings.ToLower(strings.TrimSpace(raw))) {
	case MethodCash:
		return MethodCash, nil
	case MethodUPI:
		return MethodUPI, nil
	case MethodQRPH:
		return MethodQRPH, nil
	case MethodBankTransfer:
		return MethodBankTransfer, nil
	case MethodCheque:
		return MethodCheque, nil
	case MethodOther:
		return MethodOther, nil
	}
	return "", fmt.Errorf("%q is not a collection method this tool knows", raw)
}

// Bucket is the board column a method falls in.
type Bucket string

const (
	// BucketCash is physical money that went into somebody's pocket on the way
	// back to the office.
	BucketCash Bucket = "cash"
	// BucketDigital is money said to have gone straight to an account.
	BucketDigital Bucket = "digital"
	// BucketOther is everything whose arrival is neither immediate nor
	// instantaneous — a cheque, or something the operator described in words.
	BucketOther Bucket = "other"
)

// Bucket maps a method to a board column.
func (m Method) Bucket() Bucket {
	switch m {
	case MethodCash:
		return BucketCash
	case MethodUPI, MethodQRPH, MethodBankTransfer:
		return BucketDigital
	}
	return BucketOther
}

// Label is what the interface prints.
func (m Method) Label() string {
	switch m {
	case MethodCash:
		return "Cash"
	case MethodUPI:
		return "UPI"
	case MethodQRPH:
		return "QR Ph"
	case MethodBankTransfer:
		return "Bank transfer"
	case MethodCheque:
		return "Cheque"
	case MethodOther:
		return "Other"
	}
	return string(m)
}

// NeedsReference is true where the operator should have a reference number to
// type in. Cash has none, and the tool says "no reference" rather than
// pretending otherwise.
func (m Method) NeedsReference() bool {
	switch m {
	case MethodUPI, MethodQRPH, MethodBankTransfer, MethodCheque:
		return true
	}
	return false
}

// AllMethods is the list the interface builds its options from, so the options
// and the parser cannot drift apart.
func AllMethods() []Method {
	return []Method{MethodCash, MethodUPI, MethodQRPH, MethodBankTransfer, MethodCheque, MethodOther}
}

// Kind is what an entry records.
type Kind string

const (
	// KindInvoice is an amount owed by a named customer.
	KindInvoice Kind = "invoice"
	// KindVoid cancels an invoice raised in error, naming it and saying why.
	// The invoice row stays; this one supersedes it.
	KindVoid Kind = "void"
	// KindCollection is somebody attesting that they took money.
	KindCollection Kind = "collection"
	// KindReversal supersedes a collection — it was entered twice, or against
	// the wrong invoice, or the cash never reached the office.
	KindReversal Kind = "reversal"
	// KindReconciliation is an owner saying they found a collection in a bank
	// statement or in a cash count. It is still an attestation, by a second
	// person against a named source, and the tool labels it as one.
	KindReconciliation Kind = "reconciliation"
	// KindPayeeChange records that the firm's own payment details changed. A
	// technician cannot substitute their own address into a generated code, but
	// anyone who edits the settings leaves this row behind.
	KindPayeeChange Kind = "payee-change"
)

// Entry is one row of the register. One struct covers every kind, with the
// fields a kind does not use left out of the JSON, so the data file reads
// plainly and an entry can never be half one kind and half another: Validate
// refuses any field that does not belong to the kind.
type Entry struct {
	// Seq is the row's position, from 1. It is assigned on append, never
	// reused, and never changed.
	Seq int `json:"seq"`
	// Kind is what this row records.
	Kind Kind `json:"kind"`
	// RecordedAt is this machine's clock at the moment the row was appended.
	// Nobody supplies it and nothing changes it. It is not the day the money
	// moved — see CollectedOn.
	RecordedAt time.Time `json:"recordedAt"`
	// Actor is who typed it. Declared, not authenticated.
	Actor string `json:"actor"`

	// Invoice is the firm's own invoice reference, carried by every row that
	// concerns one.
	Invoice string `json:"invoice,omitempty"`
	// Customer is who owes it. Personal data: it stays in the local file.
	Customer string `json:"customer,omitempty"`
	// Amount is the invoice amount, or the amount collected.
	Amount *Amount `json:"amount,omitempty"`
	// RaisedOn is the day the invoice is dated, as asserted by whoever raised
	// it.
	RaisedOn Date `json:"raisedOn,omitempty"`
	// DueOn is the day it falls due, if the firm sets one.
	DueOn Date `json:"dueOn,omitempty"`

	// Method is how the money was said to have moved.
	Method Method `json:"method,omitempty"`
	// CollectedOn is the day the actor SAYS the money changed hands. Their
	// claim, not this tool's observation.
	CollectedOn Date `json:"collectedOn,omitempty"`
	// Evidence is the reference number the actor typed: a UPI reference, a
	// cheque number, a receipt book number. Personal data, and never used in
	// an export filename.
	Evidence string `json:"evidence,omitempty"`

	// Supersedes is the seq of the row this one cancels, for a void or a
	// reversal.
	Supersedes int `json:"supersedes,omitempty"`
	// Confirms is the seq of the collection a reconciliation confirms.
	Confirms int `json:"confirms,omitempty"`
	// Source is where a reconciliation was checked against, in the owner's own
	// words: "HDFC current account statement, 14 Dec" or "cash box count".
	Source string `json:"source,omitempty"`
	// Reason is why a void or a reversal happened.
	Reason string `json:"reason,omitempty"`
	// Was and Now record a payee change, so an address swap is visible.
	Was string `json:"was,omitempty"`
	Now string `json:"now,omitempty"`
	// Note is anything else the operator wanted on the row.
	Note string `json:"note,omitempty"`
}

// Actor is somebody on the firm's roster.
type Actor struct {
	Name   string `json:"name"`
	Role   Role   `json:"role"`
	Active bool   `json:"active"`
}

// ProofStamp records that a human opened one of this tool's generated codes
// with a real payment application and it worked. Until that has happened the
// interface stamps every code UNVERIFIED, because this tool's payload layouts
// could not be checked against the published specifications — see emv.go and
// upi.go.
type ProofStamp struct {
	Proven bool   `json:"proven"`
	On     Date   `json:"on,omitempty"`
	By     string `json:"by,omitempty"`
	App    string `json:"app,omitempty"`
}

// UPIPayee is where UPI money goes. It belongs to the firm, is set once by an
// owner, and is read only from here when a code is built.
type UPIPayee struct {
	VPA  string `json:"vpa"`
	Name string `json:"name"`
}

// QRPHPayee is the merchant identity a QR Ph payload carries, exactly as the
// firm's acquiring bank gave it to them.
type QRPHPayee struct {
	AccountTemplate string       `json:"accountTemplate"`
	AccountObjects  []QRPHObject `json:"accountObjects"`
	MerchantName    string       `json:"merchantName"`
	MerchantCity    string       `json:"merchantCity"`
}

// Firm is the one place the firm's own payment details live.
//
// A technician never supplies a payee. The request that asks for a code names
// an invoice and a rail and nothing else; everything a customer's application
// would pay to is read from here. That is tested — see TestQRCarriesFirmPayee
// and TestCollectionRequestCannotCarryAPayee.
type Firm struct {
	Name         string     `json:"name"`
	Currency     Currency   `json:"currency"`
	CategoryCode string     `json:"categoryCode,omitempty"`
	Terminal     string     `json:"terminal,omitempty"`
	UPI          UPIPayee   `json:"upi"`
	QRPH         QRPHPayee  `json:"qrph"`
	UPIProven    ProofStamp `json:"upiProven"`
	QRPHProven   ProofStamp `json:"qrphProven"`
}

// Ledger is the whole data file: the firm's settings, its roster, and the
// append-only register.
type Ledger struct {
	Firm    Firm    `json:"firm"`
	Actors  []Actor `json:"actors"`
	Entries []Entry `json:"entries"`
}

// New starts an empty ledger. A new ledger has no roster and no payee: the
// operator supplies both, and the tool refuses to build a code until they
// have, rather than shipping a placeholder address somebody might leave in.
func New() *Ledger {
	return &Ledger{
		Firm:    Firm{Currency: INR},
		Actors:  []Actor{},
		Entries: []Entry{},
	}
}

// Normalise fixes up a file loaded from disk: nil slices, a missing currency,
// and sequence numbers, which are the row's position and are reasserted on
// load so a hand-edited file cannot give two rows the same number.
func (l *Ledger) Normalise() {
	if l.Actors == nil {
		l.Actors = []Actor{}
	}
	if l.Entries == nil {
		l.Entries = []Entry{}
	}
	if l.Firm.QRPH.AccountObjects == nil {
		l.Firm.QRPH.AccountObjects = []QRPHObject{}
	}
	if _, err := ParseCurrency(string(l.Firm.Currency)); err != nil {
		l.Firm.Currency = INR
	}
	for i := range l.Entries {
		l.Entries[i].Seq = i + 1
	}
}

// ActorNamed finds somebody on the roster.
func (l *Ledger) ActorNamed(name string) (Actor, bool) {
	wanted := strings.TrimSpace(name)
	for _, actor := range l.Actors {
		if strings.EqualFold(actor.Name, wanted) {
			return actor, true
		}
	}
	return Actor{}, false
}

// PutActor adds somebody to the roster or changes their role. The roster is
// not part of the register: past entries keep the name that was on them
// whatever happens here, so append-only is untouched.
func (l *Ledger) PutActor(actor Actor) error {
	name := strings.TrimSpace(actor.Name)
	if name == "" {
		return errors.New("somebody on the roster needs a name")
	}
	if len([]rune(name)) > 80 {
		return errors.New("that name is too long")
	}
	role, err := ParseRole(string(actor.Role))
	if err != nil {
		return err
	}
	for i := range l.Actors {
		if strings.EqualFold(l.Actors[i].Name, name) {
			l.Actors[i].Role = role
			l.Actors[i].Active = actor.Active
			return nil
		}
	}
	l.Actors = append(l.Actors, Actor{Name: name, Role: role, Active: actor.Active})
	sort.SliceStable(l.Actors, func(i, j int) bool { return l.Actors[i].Name < l.Actors[j].Name })
	return nil
}

// EntryAt returns the row with that sequence number.
func (l *Ledger) EntryAt(seq int) (Entry, bool) {
	if seq < 1 || seq > len(l.Entries) {
		return Entry{}, false
	}
	return l.Entries[seq-1], true
}

// Append validates an entry, stamps it, and puts it on the end of the register.
// It is the only way an entry gets into the ledger, and there is deliberately
// no counterpart that takes one out.
func (l *Ledger) Append(in Entry, now time.Time) (Entry, error) {
	entry := in
	entry.Seq = len(l.Entries) + 1
	entry.RecordedAt = now.Round(time.Second)
	entry.Actor = strings.TrimSpace(entry.Actor)

	if err := l.validate(&entry); err != nil {
		return Entry{}, err
	}
	l.Entries = append(l.Entries, entry)
	return entry, nil
}

// maxText caps the free-text fields so a paste accident cannot bloat the file.
const maxText = 200

func (l *Ledger) validate(entry *Entry) error {
	actor, known := l.ActorNamed(entry.Actor)
	if entry.Actor == "" {
		return errors.New("every row carries the name of whoever entered it; pick yourself from the roster")
	}
	if !known {
		return fmt.Errorf("%q is not on the roster — add them under Roster before they record anything, so the name on the row means something", entry.Actor)
	}
	if !actor.Active {
		return fmt.Errorf("%s is marked as no longer with the firm; make them active again to record under their name", actor.Name)
	}
	entry.Actor = actor.Name // the roster's spelling wins, so the board groups

	for _, field := range []string{entry.Customer, entry.Invoice, entry.Evidence, entry.Source, entry.Reason, entry.Note, entry.Was, entry.Now} {
		if len([]rune(field)) > maxText {
			return fmt.Errorf("one of the fields on this row is longer than %d characters", maxText)
		}
	}
	entry.Invoice = strings.TrimSpace(entry.Invoice)
	entry.Customer = strings.TrimSpace(entry.Customer)
	entry.Evidence = strings.TrimSpace(entry.Evidence)

	today := DateOf(entry.RecordedAt)

	switch entry.Kind {
	case KindInvoice:
		return l.validateInvoice(entry, today)
	case KindVoid:
		return l.validateVoid(entry, actor)
	case KindCollection:
		return l.validateCollection(entry, today)
	case KindReversal:
		return l.validateReversal(entry)
	case KindReconciliation:
		return l.validateReconciliation(entry, actor)
	case KindPayeeChange:
		if actor.Role != RoleOwner {
			return fmt.Errorf("%s is a technician; only an owner changes where the money is collected to", actor.Name)
		}
		if entry.Now == "" {
			return errors.New("a payee change records what it changed to")
		}
		return nil
	}
	return fmt.Errorf("%q is not a kind of entry this register holds", entry.Kind)
}

func (l *Ledger) validateInvoice(entry *Entry, today Date) error {
	if entry.Invoice == "" {
		return errors.New("an invoice needs the reference your own invoice carries")
	}
	if entry.Customer == "" {
		return errors.New("an invoice needs the customer it was raised on")
	}
	if entry.Amount == nil {
		return errors.New("an invoice needs an amount")
	}
	if err := entry.Amount.Validate(); err != nil {
		return err
	}
	if entry.Amount.Currency != l.Firm.Currency {
		return fmt.Errorf("the firm collects in %s but this invoice is in %s", l.Firm.Currency, entry.Amount.Currency)
	}
	if _, found := l.invoiceEntry(entry.Invoice); found {
		return fmt.Errorf("invoice %s is already on the register — a second one with the same reference would make the dues ambiguous, so raise it under its own reference or void the first", entry.Invoice)
	}
	if entry.RaisedOn.Zero() {
		entry.RaisedOn = today
	}
	if entry.RaisedOn.After(today) {
		return fmt.Errorf("invoice %s is dated %s, which is after today — this tool does not forward-date a register", entry.Invoice, entry.RaisedOn)
	}
	if !entry.DueOn.Zero() && entry.DueOn.Before(entry.RaisedOn) {
		return fmt.Errorf("invoice %s falls due on %s, before it was raised on %s", entry.Invoice, entry.DueOn, entry.RaisedOn)
	}
	entry.Method, entry.CollectedOn, entry.Evidence = "", Date{}, ""
	entry.Supersedes, entry.Confirms = 0, 0
	return nil
}

func (l *Ledger) validateVoid(entry *Entry, actor Actor) error {
	if actor.Role != RoleOwner {
		return fmt.Errorf("%s is a technician; only an owner voids an invoice", actor.Name)
	}
	if strings.TrimSpace(entry.Reason) == "" {
		return errors.New("voiding an invoice records why, because the row stays on the register for good")
	}
	target, found := l.invoiceEntry(entry.Invoice)
	if !found {
		return fmt.Errorf("no invoice %s is on the register", entry.Invoice)
	}
	if l.supersededBy(target.Seq) != 0 {
		return fmt.Errorf("invoice %s has already been voided", entry.Invoice)
	}
	for _, other := range l.Entries {
		if other.Kind == KindCollection && other.Invoice == target.Invoice && l.supersededBy(other.Seq) == 0 {
			return fmt.Errorf("invoice %s has a collection against it at row %d — reverse that first, so the money does not disappear with the invoice", entry.Invoice, other.Seq)
		}
	}
	entry.Supersedes = target.Seq
	entry.Amount, entry.Method, entry.CollectedOn, entry.Evidence = nil, "", Date{}, ""
	entry.Confirms = 0
	return nil
}

func (l *Ledger) validateCollection(entry *Entry, today Date) error {
	invoice, found := l.invoiceEntry(entry.Invoice)
	if !found {
		return fmt.Errorf("no invoice %s is on the register — raise it first, so there is something for this collection to be against", entry.Invoice)
	}
	if l.supersededBy(invoice.Seq) != 0 {
		return fmt.Errorf("invoice %s has been voided", entry.Invoice)
	}
	method, err := ParseMethod(string(entry.Method))
	if err != nil {
		return err
	}
	entry.Method = method
	if entry.Amount == nil {
		return errors.New("a collection needs the amount taken")
	}
	if err := entry.Amount.Validate(); err != nil {
		return err
	}
	if entry.Amount.Currency != l.Firm.Currency {
		return fmt.Errorf("the firm collects in %s but this collection is in %s", l.Firm.Currency, entry.Amount.Currency)
	}
	if method.NeedsReference() && entry.Evidence == "" {
		return fmt.Errorf("a %s collection needs the reference number you can read back — it is the only evidence this row will ever carry", method.Label())
	}
	if entry.CollectedOn.Zero() {
		return errors.New("a collection needs the day the money actually changed hands, which may not be today")
	}
	if entry.CollectedOn.After(today) {
		return fmt.Errorf("the money is said to have changed hands on %s, which is after today — a collection cannot be recorded before it happens", entry.CollectedOn)
	}
	if entry.CollectedOn.Before(invoice.RaisedOn) {
		return fmt.Errorf("the money is said to have changed hands on %s, before invoice %s was raised on %s", entry.CollectedOn, invoice.Invoice, invoice.RaisedOn)
	}
	entry.Customer = invoice.Customer
	entry.Supersedes, entry.Confirms = 0, 0
	entry.RaisedOn, entry.DueOn = Date{}, Date{}
	return nil
}

func (l *Ledger) validateReversal(entry *Entry) error {
	if strings.TrimSpace(entry.Reason) == "" {
		return errors.New("a reversal records why, because both rows stay on the register for good")
	}
	target, found := l.EntryAt(entry.Supersedes)
	if !found {
		return fmt.Errorf("there is no row %d to reverse", entry.Supersedes)
	}
	if target.Kind != KindCollection {
		return fmt.Errorf("row %d is a %s, not a collection; only a collection is reversed", entry.Supersedes, target.Kind)
	}
	if other := l.supersededBy(target.Seq); other != 0 {
		return fmt.Errorf("row %d was already reversed by row %d", entry.Supersedes, other)
	}
	entry.Invoice = target.Invoice
	entry.Customer = target.Customer
	entry.Amount = target.Amount
	entry.Method = target.Method
	entry.CollectedOn, entry.Evidence = Date{}, ""
	entry.Confirms = 0
	return nil
}

func (l *Ledger) validateReconciliation(entry *Entry, actor Actor) error {
	if actor.Role != RoleOwner {
		return fmt.Errorf("%s is a technician; the person who collected does not also sign it off, so only an owner reconciles", actor.Name)
	}
	if strings.TrimSpace(entry.Source) == "" {
		return errors.New("a reconciliation names what you checked it against — a statement, a cash count — because the source is what makes it worth more than the collection row")
	}
	target, found := l.EntryAt(entry.Confirms)
	if !found {
		return fmt.Errorf("there is no row %d to reconcile", entry.Confirms)
	}
	if target.Kind != KindCollection {
		return fmt.Errorf("row %d is a %s, not a collection", entry.Confirms, target.Kind)
	}
	if other := l.supersededBy(target.Seq); other != 0 {
		return fmt.Errorf("row %d was reversed by row %d; there is nothing to reconcile", entry.Confirms, other)
	}
	if other := l.reconciledBy(target.Seq); other != 0 {
		return fmt.Errorf("row %d was already reconciled by row %d", entry.Confirms, other)
	}
	entry.Invoice = target.Invoice
	entry.Customer = target.Customer
	entry.Amount = target.Amount
	entry.Method = target.Method
	entry.Supersedes = 0
	entry.CollectedOn, entry.Evidence = Date{}, ""
	return nil
}

// invoiceEntry finds the row that raised an invoice.
func (l *Ledger) invoiceEntry(reference string) (Entry, bool) {
	wanted := strings.TrimSpace(reference)
	if wanted == "" {
		return Entry{}, false
	}
	for _, entry := range l.Entries {
		if entry.Kind == KindInvoice && strings.EqualFold(entry.Invoice, wanted) {
			return entry, true
		}
	}
	return Entry{}, false
}

// supersededBy returns the sequence number of the row that cancels this one,
// or nought if nothing does.
func (l *Ledger) supersededBy(seq int) int {
	for _, entry := range l.Entries {
		if (entry.Kind == KindReversal || entry.Kind == KindVoid) && entry.Supersedes == seq {
			return entry.Seq
		}
	}
	return 0
}

// reconciledBy returns the sequence number of the reconciliation against this
// collection, or nought.
func (l *Ledger) reconciledBy(seq int) int {
	for _, entry := range l.Entries {
		if entry.Kind == KindReconciliation && entry.Confirms == seq {
			return entry.Seq
		}
	}
	return 0
}

// SetUPIPayee records the firm's UPI address and appends the row that says it
// changed. Both happen together or neither does.
func (l *Ledger) SetUPIPayee(payee UPIPayee, actorName string, now time.Time) error {
	vpa := strings.TrimSpace(payee.VPA)
	name := strings.TrimSpace(payee.Name)
	if !vpaPattern.MatchString(vpa) {
		return fmt.Errorf("%q does not look like a virtual payment address — it should read something like firmname@bankhandle", payee.VPA)
	}
	if name == "" {
		return errors.New("the payee name registered against that address is part of what the customer sees")
	}
	was := l.Firm.UPI.VPA
	if was == vpa && l.Firm.UPI.Name == name {
		return nil
	}
	if _, err := l.Append(Entry{
		Kind:  KindPayeeChange,
		Actor: actorName,
		Was:   was,
		Now:   vpa,
		Note:  "UPI payee address",
	}, now); err != nil {
		return err
	}
	l.Firm.UPI = UPIPayee{VPA: vpa, Name: name}
	// A changed address has not been shown to work yet.
	l.Firm.UPIProven = ProofStamp{}
	return nil
}

// SetQRPHPayee records the firm's QR Ph merchant identity and appends the row
// that says it changed.
func (l *Ledger) SetQRPHPayee(payee QRPHPayee, actorName string, now time.Time) error {
	trimmed := QRPHPayee{
		AccountTemplate: strings.TrimSpace(payee.AccountTemplate),
		MerchantName:    strings.TrimSpace(payee.MerchantName),
		MerchantCity:    strings.TrimSpace(payee.MerchantCity),
		AccountObjects:  []QRPHObject{},
	}
	for _, object := range payee.AccountObjects {
		id := strings.TrimSpace(object.ID)
		value := strings.TrimSpace(object.Value)
		if id == "" && value == "" {
			continue
		}
		trimmed.AccountObjects = append(trimmed.AccountObjects, QRPHObject{ID: id, Value: value})
	}
	// Price a payload before storing the details, so a template number outside
	// the permitted range or a value a two-digit length cannot carry is refused
	// at the form rather than producing an unscannable code in the field.
	if _, err := BuildQRPH(QRPHRequest{
		AccountTemplate: trimmed.AccountTemplate,
		AccountObjects:  trimmed.AccountObjects,
		MerchantName:    trimmed.MerchantName,
		MerchantCity:    trimmed.MerchantCity,
		Currency:        PHP,
	}); err != nil {
		return err
	}
	was := describeQRPH(l.Firm.QRPH)
	now2 := describeQRPH(trimmed)
	if was == now2 {
		return nil
	}
	if _, err := l.Append(Entry{
		Kind:  KindPayeeChange,
		Actor: actorName,
		Was:   was,
		Now:   now2,
		Note:  "QR Ph merchant identity",
	}, now); err != nil {
		return err
	}
	l.Firm.QRPH = trimmed
	l.Firm.QRPHProven = ProofStamp{}
	return nil
}

func describeQRPH(payee QRPHPayee) string {
	if payee.AccountTemplate == "" && payee.MerchantName == "" {
		return ""
	}
	parts := []string{payee.MerchantName, payee.MerchantCity, "template " + payee.AccountTemplate}
	for _, object := range payee.AccountObjects {
		parts = append(parts, object.ID+"="+object.Value)
	}
	out := strings.Join(parts, " · ")
	if len([]rune(out)) > maxText {
		out = string([]rune(out)[:maxText])
	}
	return out
}

// HasUPIPayee is true once an owner has set one.
func (f Firm) HasUPIPayee() bool { return f.UPI.VPA != "" }

// HasQRPHPayee is true once an owner has set one.
func (f Firm) HasQRPHPayee() bool {
	return f.QRPH.AccountTemplate != "" && len(f.QRPH.AccountObjects) > 0
}
