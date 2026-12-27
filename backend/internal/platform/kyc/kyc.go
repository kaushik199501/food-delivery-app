// Package kyc holds the format checks and the simulated verification shared
// by restaurant onboarding (catalog) and rider onboarding (dispatch). They
// catch typos before a person reviews anything; a verification provider
// confirms the rest once one is chosen.
package kyc

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	panRe     = regexp.MustCompile(`^[A-Z]{3}[ABCFGHLJPT][A-Z][0-9]{4}[A-Z]$`)
	ifscRe    = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	accountRe = regexp.MustCompile(`^[0-9]{9,18}$`)
	// Driving licence: state (2 letters), RTO (2 digits), year (4), number (7).
	licenceRe = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}(19|20)[0-9]{2}[0-9]{7}$`)
	// Number plate: WB02AB1234 style, or the BH series (22BH1234AB).
	plateRe   = regexp.MustCompile(`^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{4}$`)
	plateBHRe = regexp.MustCompile(`^[0-9]{2}BH[0-9]{4}[A-Z]{1,2}$`)
)

// Compact uppercases and drops spaces and dashes people type in IDs.
func Compact(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
}

// ValidPAN checks the PAN pattern; the 4th letter is the holder type.
func ValidPAN(s string) bool { return panRe.MatchString(s) }

// ValidIFSC: 4 bank letters, a zero, 6 branch characters.
func ValidIFSC(s string) bool { return ifscRe.MatchString(s) }

// ValidAccount: 9 to 18 digits.
func ValidAccount(s string) bool { return accountRe.MatchString(s) }

// ValidLicence checks a driving licence number (15 characters, compacted).
func ValidLicence(s string) bool { return licenceRe.MatchString(s) }

// ValidPlate checks a vehicle registration number (compacted).
func ValidPlate(s string) bool { return plateRe.MatchString(s) || plateBHRe.MatchString(s) }

// Last4 is what screens show of a number.
func Last4(s string) string {
	if len(s) <= 4 {
		return s
	}
	return "•••• " + s[len(s)-4:]
}

// Check is one verification result.
type Check struct {
	Status    string    `json:"status"` // verified, failed
	Note      string    `json:"note"`
	CheckedAt time.Time `json:"checked_at"`
	Simulated bool      `json:"simulated"`
}

// Verified reports whether the check passed.
func (c Check) Verified() bool { return c.Status == "verified" }

// Simulate returns a simulated result: numbers whose digits end in 0000
// fail, so testers can see a failure on purpose.
func Simulate(now time.Time, number, ok, bad string) Check {
	c := Check{Status: "verified", Note: ok, CheckedAt: now.UTC(), Simulated: true}
	if DigitsEnd0000(number) {
		c.Status, c.Note = "failed", bad
	}
	return c
}

// DigitsEnd0000 reports whether the digits in s end in 0000.
func DigitsEnd0000(s string) bool {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	return strings.HasSuffix(d, "0000")
}
