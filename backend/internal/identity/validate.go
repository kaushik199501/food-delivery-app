package identity

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// MinAge is the minimum age to hold an account. Under-18s can't enter a
// contract in India and need verifiable parental consent under the DPDP Act,
// so the app does not accept them.
const MinAge = 18

var indianMobile = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// kolkata is used to decide which calendar day it is for age checks.
var kolkata = time.FixedZone("IST", 5*3600+1800)

// NormalizePhone accepts an Indian mobile number in common forms
// ("98300 12345", "+91 9830012345", "09830012345") and returns E.164.
func NormalizePhone(in string) (string, error) {
	s := strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '(' || r == ')' {
			return -1
		}
		return r
	}, in)
	switch {
	case strings.HasPrefix(s, "+91"):
		s = s[3:]
	case len(s) == 12 && strings.HasPrefix(s, "91"):
		s = s[2:]
	case len(s) == 11 && strings.HasPrefix(s, "0"):
		s = s[1:]
	}
	if !indianMobile.MatchString(s) {
		return "", errors.New("enter a valid 10-digit Indian mobile number")
	}
	return "+91" + s, nil
}

// NormalizeEmail lower-cases and checks an email address.
func NormalizeEmail(in string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(in))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return "", errors.New("enter a valid email address")
	}
	return s, nil
}

// ParseDOB parses YYYY-MM-DD and enforces MinAge as of now (IST).
func ParseDOB(in string, now time.Time) (time.Time, error) {
	dob, err := time.Parse(time.DateOnly, in)
	if err != nil {
		return time.Time{}, errors.New("date_of_birth must be YYYY-MM-DD")
	}
	today := now.In(kolkata)
	if dob.Year() < 1900 || dob.After(today) {
		return time.Time{}, errors.New("date_of_birth is not valid")
	}
	if AgeOn(dob, today) < MinAge {
		return time.Time{}, ErrUnderage
	}
	return dob, nil
}

// AgeOn returns whole years between dob and day.
func AgeOn(dob, day time.Time) int {
	age := day.Year() - dob.Year()
	if day.Month() < dob.Month() || (day.Month() == dob.Month() && day.Day() < dob.Day()) {
		age--
	}
	return age
}

// ValidateName trims and checks a display name.
func ValidateName(in string) (string, error) {
	s := strings.TrimSpace(in)
	if n := utf8.RuneCountInString(s); n < 1 || n > 80 {
		return "", errors.New("full_name must be 1 to 80 characters")
	}
	return s, nil
}

// ValidatePassword enforces length only (NIST 800-63B): 12 to 128 characters.
func ValidatePassword(pw string) error {
	if n := utf8.RuneCountInString(pw); n < 12 || n > 128 {
		return errors.New("password must be 12 to 128 characters")
	}
	return nil
}
