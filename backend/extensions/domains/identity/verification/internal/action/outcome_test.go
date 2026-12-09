package action

import "testing"

func TestAppliedRequiresCompletedFactorOrMailAction(t *testing.T) {
	committed := map[FactorCode]bool{EmailConfirmed: true, Created: true, Confirmed: true, TOTPDisabled: true, EmailDisabled: true}
	for code := UnknownFactor; code <= EmailDisabled; code++ {
		if (Factor{Code: code}).Applied() != committed[code] {
			t.Fatalf("factor action %d misclassified", code)
		}
	}
	for code := UnknownSend; code <= Sent; code++ {
		if (Delivery{Code: code}).Applied() != (code == Sent) {
			t.Fatalf("mail action %d misclassified", code)
		}
	}
}
