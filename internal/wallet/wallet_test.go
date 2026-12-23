package wallet

import "testing"

func TestHide(t *testing.T) {
	values := map[string]string{"TOKEN": "abc123456", "LONG": "abc123456789", "PIN": "1234"}
	if got := Hide("a abc123456789 b abc123456 c 1234", values); got != "a [secret LONG] b [secret TOKEN] c 1234" {
		t.Errorf("got %q", got)
	}
}

func TestCheck(t *testing.T) {
	for _, tt := range []struct {
		names []string
		ok    bool
	}{
		{nil, true},
		{[]string{"loja/A", "loja/B", "videos/C"}, true},
		{[]string{"loja/A", "loja/A"}, true},
		{[]string{"loja/A", "videos/A"}, false},
		{[]string{"A"}, false},
		{[]string{"/A"}, false},
		{[]string{"loja/"}, false},
	} {
		if err := Check(tt.names); (err == nil) != tt.ok {
			t.Errorf("Check(%q) = %v", tt.names, err)
		}
	}
	for key, ok := range map[string]bool{"API_KEY": true, "_x9": true, "9X": false, "A-B": false, "A B": false, "": false, "A=1": false} {
		if ValidKey(key) != ok {
			t.Errorf("ValidKey(%q) = %v", key, !ok)
		}
	}
}
