// Package phone normalises Indian mobile numbers.
package phone

import (
	"errors"
	"regexp"
	"strings"
)

var indianMobile = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// ErrInvalid is returned for anything that isn't an Indian mobile number.
var ErrInvalid = errors.New("enter a valid 10-digit Indian mobile number")

// Normalize accepts an Indian mobile number in common forms
// ("98300 12345", "+91 9830012345", "09830012345") and returns E.164.
func Normalize(in string) (string, error) {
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
		return "", ErrInvalid
	}
	return "+91" + s, nil
}
