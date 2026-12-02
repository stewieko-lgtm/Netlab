package netplumb

import "testing"

func TestTeardownPrefixValidation(t *testing.T) {
	for _, p := range []string{"", "nl", "nlabc", "nl1234567", "xx12345678", "nl 1234567a", "nl12345678/"} {
		if err := Teardown(p); err == nil {
			t.Errorf("Teardown(%q) hata dönmeliydi", p)
		}
	}
}
