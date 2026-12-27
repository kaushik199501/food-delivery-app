package catalog

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/kyc"
)

// Format checks for Indian business identifiers. They catch typos before an
// application reaches a person; the verification providers confirm the rest.

var (
	fssaiRe  = regexp.MustCompile(`^[12][0-9]{13}$`)
	gstinRe  = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	mobileRe = regexp.MustCompile(`^[6-9][0-9]{9}$`)
)

// compact uppercases and drops spaces and dashes people type in IDs.
func compact(s string) string { return kyc.Compact(s) }

// ValidFSSAI: 14 digits, starting 1 (licence) or 2 (registration).
func ValidFSSAI(s string) bool { return fssaiRe.MatchString(s) }

// Shared checks (platform/kyc).
var (
	ValidPAN     = kyc.ValidPAN
	ValidIFSC    = kyc.ValidIFSC
	ValidAccount = kyc.ValidAccount
)

// ValidGSTIN checks the pattern and the check character (mod 36).
func ValidGSTIN(s string) bool {
	if !gstinRe.MatchString(s) {
		return false
	}
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(chars, s[i])
		f := 1
		if i%2 == 1 {
			f = 2
		}
		p := v * f
		sum += p/36 + p%36
	}
	return chars[(36-sum%36)%36] == s[14]
}

// GSTINHasPAN: characters 3 to 12 of a GSTIN are the holder's PAN.
func GSTINHasPAN(gstin, pan string) bool { return len(gstin) == 15 && gstin[2:12] == pan }

// NormalizeMobile accepts 10 digits with or without +91 or a leading 0.
func NormalizeMobile(s string) (string, bool) {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	switch {
	case len(d) == 12 && strings.HasPrefix(d, "91"):
		d = d[2:]
	case len(d) == 11 && d[0] == '0':
		d = d[1:]
	}
	if !mobileRe.MatchString(d) {
		return "", false
	}
	return "+91" + d, true
}

// Check is one verification result, shown to the admin reviewing.
type Check = kyc.Check

// Verifier confirms identifiers with the government or bank systems. The
// providers are not chosen yet, so SimulatedVerifier stands in.
type Verifier interface {
	FSSAI(ctx context.Context, number, outletName string) Check
	PAN(ctx context.Context, pan, legalName string) Check
	GSTIN(ctx context.Context, gstin, legalName string) Check
	// Bank does a "penny drop": a ₹1 credit that returns the holder's name.
	Bank(ctx context.Context, account, ifsc, holderName string) Check
}

// SimulatedVerifier passes every well-formed number except ones whose digits
// end in 0000, so testers can see a failure on purpose.
type SimulatedVerifier struct{ Now func() time.Time }

func (v SimulatedVerifier) result(fail bool, ok, bad string) Check {
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	c := Check{Status: "verified", Note: ok, CheckedAt: now().UTC(), Simulated: true}
	if fail {
		c.Status, c.Note = "failed", bad
	}
	return c
}

func digitsEnd0000(s string) bool { return kyc.DigitsEnd0000(s) }

func (v SimulatedVerifier) FSSAI(_ context.Context, n, outlet string) Check {
	return v.result(digitsEnd0000(n), "Licence active for "+outlet, "No active licence with this number")
}

func (v SimulatedVerifier) PAN(_ context.Context, pan, name string) Check {
	return v.result(digitsEnd0000(pan), "PAN valid, name on record: "+strings.ToUpper(name), "PAN not found")
}

func (v SimulatedVerifier) GSTIN(_ context.Context, g, name string) Check {
	return v.result(digitsEnd0000(g[:12]), "GSTIN active, legal name: "+strings.ToUpper(name), "GSTIN not active")
}

func (v SimulatedVerifier) Bank(_ context.Context, account, _, holder string) Check {
	return v.result(digitsEnd0000(account), "₹1 credited, account holder: "+strings.ToUpper(holder), "Bank couldn't credit this account")
}
