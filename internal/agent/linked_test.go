package agent

import (
	"strings"
	"testing"
)

func TestPreambleLinked(t *testing.T) {
	p := Preamble(nil, nil, nil, nil, nil, nil, nil, "", "", "", "en", Linked{Slug: "ana", Kind: "google", Email: "ana@example.com", Services: []string{"mail", "files"}},
		Linked{Slug: "work", Kind: "microsoft", Email: "ana@work.example", Services: []string{"calendar"}})
	for _, want := range []string{
		"- Use the account ana@example.com, which gave mail, files: nexus_api POST /api/accounts/ana/call with",
		"Each new email in its inbox comes as an event account.ana.email.",
		"to Microsoft Graph (https://graph.microsoft.com/v1.0/me/...)",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("no %q in\n%s", want, p)
		}
	}
	if strings.Contains(p, "account.work.email") {
		t.Error("an account that didn't give its mail has no email events")
	}
}
