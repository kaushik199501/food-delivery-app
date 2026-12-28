package notify

import "testing"

func TestTemplatesComplete(t *testing.T) {
	for key, byLocale := range templates {
		for _, l := range []string{"en", "bn", "hi"} {
			if _, ok := byLocale[l]; !ok {
				t.Errorf("%s has no %s text", key, l)
			}
		}
	}
	got := render("order.accepted", "hi", map[string]string{"code": "K7P-2QX"})
	if got.Title != "ऑर्डर K7P-2QX स्वीकार हुआ" {
		t.Fatalf("render: %+v", got)
	}
	if render("order.accepted", "ta", nil).Title != "Order {code} accepted" {
		t.Fatal("unknown locale should fall back to English")
	}
}

func TestRupees(t *testing.T) {
	for in, want := range map[int64]string{0: "₹0", 60140: "₹601.40", 123456700: "₹12,34,567", 99900: "₹999"} {
		if got := rupees(in); got != want {
			t.Errorf("rupees(%d) = %s, want %s", in, got, want)
		}
	}
}
