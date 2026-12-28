package orders

import "testing"

func TestReviewProblem(t *testing.T) {
	cases := map[string]bool{
		"Biryani was great, loved the aloo":        false,
		"Call me on 98300 12345 for bulk orders":   true,
		"+91-9830012345":                           true,
		"Order no 1234567 was late":                false,
		"visit www.cheapfood.in":                   true,
		"mail me at a.b@example.com":               true,
		"fucking cold food":                        true,
		"Scunthorpe style dishes":                  false,
		"khub baje, bokachoda delivery":            true,
		"একদম বাজে, হারামি":                        true,
		"खाना बहुत अच्छा था":                       false,
		"The mutton was a bit chewy but tasty 4/5": false,
	}
	for text, flagged := range cases {
		if got := reviewProblem(text) != ""; got != flagged {
			t.Errorf("%q: flagged %v, want %v (%s)", text, got, flagged, reviewProblem(text))
		}
	}
}
