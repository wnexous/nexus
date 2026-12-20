package browser

import (
	"context"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// A form of the fiddly kind: a date, a time, a date in pieces that only
// listen to keys, money behind a mask that only listens to keys, and boxes.
const fiddlyPage = `<!doctype html><html lang=pt><meta charset=utf-8><title>Cadastro</title><body>
<p id=lang></p>
<label>Nascimento <input type=date id=nasc></label>
<label>Hora <input type=time id=hora></label>
<div role=group aria-label=Início><span role=spinbutton tabindex=0 aria-label=Dia id=dia aria-valuenow=0>0</span></div>
<label>Pretensão <input id=sal inputmode=numeric></label>
<button id=enviar disabled>Enviar</button>
<div role=checkbox aria-checked=false tabindex=0 id=termos>Aceito os termos</div>
<div role=checkbox aria-checked=false tabindex=0>Caixa morta</div>
<p id=out></p>
<script>
lang.textContent = 'lang ' + navigator.language;
const show = () => out.textContent = 'nasc=' + nasc.value + ' hora=' + hora.value + ' dia=' + dia.textContent + ' sal=' + sal.value + ' termos=' + termos.getAttribute('aria-checked');
nasc.onchange = hora.onchange = show;
dia.onkeydown = e => { if (/^\d$/.test(e.key)) { e.preventDefault(); dia.textContent = String(+(dia.textContent + e.key) % 100); show(); } };
let cents = '';
sal.onkeydown = e => {
	if (/^\d$/.test(e.key)) cents += e.key; else if (e.key === 'Backspace') cents = ''; else if (e.key.length === 1) {} else return;
	e.preventDefault();
	sal.value = cents ? 'R$ ' + (+cents).toLocaleString('pt-BR') : '';
	enviar.disabled = !cents;
	show();
};
termos.onclick = () => { termos.setAttribute('aria-checked', String(termos.getAttribute('aria-checked') !== 'true')); show(); };
</script>
</body></html>`

// TestFiddlyForm types and clicks as a person does. It needs a browsers'
// host.
func TestFiddlyForm(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "cadastro", Name: "Cadastro", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "cadastro", User)
	defer m.Forget(context.Background(), "cadastro", User)
	text, err := m.Act(ctx, User, "cadastro", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(fiddlyPage)})
	if err != nil {
		t.Fatal(err)
	}
	ref := func(label string) int {
		t.Helper()
		found := regexp.MustCompile(`\[(\d+)\][^\n]*` + regexp.QuoteMeta(label)).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("no %q in the page:\n%s", label, text)
		}
		n, _ := strconv.Atoi(found[1])
		return n
	}
	act := func(a Action) {
		t.Helper()
		if text, err = m.Act(ctx, User, "cadastro", a); err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
	}
	if strings.Contains(text, `spinbutton "Day"`) || strings.Contains(text, `spinbutton "Dia"`) && strings.Count(text, "spinbutton") > 1 {
		t.Fatalf("the pieces of a date field got numbers:\n%s", text)
	}

	// A date as the page shows it, in the order of the browser's language.
	want := "2003-06-10"
	if strings.Contains(text, "lang en-US") {
		want = "2003-10-06"
	}
	act(Action{Kind: "type", Ref: ref(`date field "Nascimento"`), Text: "10/06/2003"})
	act(Action{Kind: "type", Ref: ref(`time field "Hora"`), Text: "14h30"})
	act(Action{Kind: "type", Ref: ref(`spinbutton "Dia"`), Text: "10"})
	act(Action{Kind: "type", Ref: ref(`"Pretensão"`), Text: "14000"})
	act(Action{Kind: "click", Ref: ref(`checkbox "Aceito os termos"`)})
	if !strings.Contains(text, "nasc="+want+" hora=14:30 dia=10 sal=R$ 14.000 termos=true") {
		t.Fatalf("the form didn't get what was typed (want %s):\n%s", want, text)
	}
	if strings.Contains(text, `button "Enviar" (disabled)`) {
		t.Fatalf("the mask didn't run:\n%s", text)
	}
	act(Action{Kind: "type", Ref: ref(`date field "Nascimento"`), Text: "2001-02-03"})
	if !strings.Contains(text, "nasc=2001-02-03") {
		t.Fatalf("the date as the field keeps it:\n%s", text)
	}

	var mistake Mistake
	for _, a := range []Action{
		{Kind: "type", Ref: ref(`date field "Nascimento"`), Text: "amanhã"},
		{Kind: "type", Ref: ref(`checkbox "Aceito os termos"`), Text: "sim"},
		{Kind: "click", Ref: ref(`checkbox "Caixa morta"`)},
	} {
		if _, err := m.Act(ctx, User, "cadastro", a); !errors.As(err, &mistake) {
			t.Errorf("%+v: %v", a, err)
		}
	}
}
