package orders

import (
	"regexp"
	"strings"
	"unicode"
)

// Reviews are published at once unless something in them needs a person:
// contact details (phone numbers, emails, links) or abuse. The word list is
// small on purpose (common English, Hindi and Bengali abuse, as typed in
// Latin letters and in script); moderators catch the rest from reports.
var (
	phoneLike = regexp.MustCompile(`(?:\+?91[\s-]*)?[6-9](?:[\s-]*\d){9}`)
	linkLike  = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9-]+\.(com|in|net|org|co|io|me|ly)\b)`)
	emailLike = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`)
	abuse     = []string{
		"fuck", "shit", "bitch", "bastard", "asshole", "dick", "cunt", "slut", "whore",
		"chutiya", "chutiye", "madarchod", "behenchod", "bhenchod", "bhosdi", "gandu", "harami", "randi", "kamina",
		"bokachoda", "shuorer", "khanki",
		"चूतिया", "मादरचोद", "बहनचोद", "भोसड़ी", "गांडू", "हरामी", "रंडी", "कमीना",
		"চুদি", "বোকাচোদা", "খানকি", "মাগি", "শুয়োরের", "হারামি",
	}
)

// reviewProblem says why a review needs a person before it is shown, or "".
func reviewProblem(text string) string {
	switch {
	case phoneLike.MatchString(text):
		return "has a phone number"
	case emailLike.MatchString(text):
		return "has an email address"
	case linkLike.MatchString(text):
		return "has a link"
	}
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
	})
	for _, w := range words {
		for _, bad := range abuse {
			// Latin words match whole or as a prefix ("fucking"); script words anywhere in the word.
			if w == bad || (len(bad) >= 4 && strings.HasPrefix(w, bad)) || (bad[0] >= 0x80 && strings.Contains(w, bad)) {
				return "may be abusive"
			}
		}
	}
	return ""
}
