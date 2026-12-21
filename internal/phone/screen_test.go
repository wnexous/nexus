package phone

import (
	"os"
	"strings"
	"testing"
)

func TestScreen(t *testing.T) {
	dump, err := os.ReadFile("testdata/settings.xml")
	if err != nil {
		t.Fatal(err)
	}
	text, elements := screen(dump, 720, 1280)
	t.Log("\n" + text)
	if len(elements) == 0 {
		t.Fatal("no elements")
	}
	if !strings.Contains(text, "[1] ") {
		t.Errorf("no numbers: %s", text)
	}
	for _, e := range elements {
		if e.X <= 0 || e.Y <= 0 || e.X > 720 || e.Y > 1280 {
			t.Errorf("element %d outside the screen: %+v", e.N, e)
		}
	}
	if text, _ := screen([]byte("ERROR: null root node"), 720, 1280); !strings.Contains(text, "couldn't be read") {
		t.Errorf("a failed dump: %s", text)
	}
}

func TestTyped(t *testing.T) {
	got := strings.Join(typed("oi mundo\nok"), "; ")
	want := `input text 'oi%smundo'; input keyevent KEYCODE_ENTER; input text 'ok'`
	if got != want {
		t.Errorf("typed = %s", got)
	}
	if ascii("olá") == nil || ascii("hello, world!") != nil {
		t.Error("ascii")
	}
}

func TestApp(t *testing.T) {
	if got := app("  mCurrentFocus=Window{6472986 u0 com.android.gallery3d/com.android.gallery3d.app.GalleryActivity}"); got != "com.android.gallery3d/com.android.gallery3d.app.GalleryActivity" {
		t.Errorf("app = %q", got)
	}
}
