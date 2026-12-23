package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"nexus/internal/caller"
	"nexus/internal/files"
	"nexus/internal/phone"
)

// The tools of the phones: real Androids that keep their apps and logins,
// which the agent drives on the screen as text and a person watches and
// touches.

type (
	phoneArgs struct {
		Phone string `json:"phone"`
	}
	phoneOpenArgs struct {
		Phone string `json:"phone"`
		App   string `json:"app"`
		URL   string `json:"url"`
	}
	phoneTapArgs struct {
		Phone  string `json:"phone"`
		Ref    int    `json:"ref"`
		X      int    `json:"x"`
		Y      int    `json:"y"`
		Long   bool   `json:"long"`
		Double bool   `json:"double"`
	}
	phoneTypeArgs struct {
		Phone string `json:"phone"`
		Ref   int    `json:"ref"`
		Text  string `json:"text"`
		Enter bool   `json:"enter"`
	}
	phoneSwipeArgs struct {
		Phone     string `json:"phone"`
		Direction string `json:"direction"`
		X         int    `json:"x"`
		Y         int    `json:"y"`
		X2        int    `json:"x2"`
		Y2        int    `json:"y2"`
		Ms        int    `json:"ms"`
	}
	phoneKeyArgs struct {
		Phone string `json:"phone"`
		Key   string `json:"key"`
		Times int    `json:"times"`
	}
	phoneSeeArgs struct {
		Phone string `json:"phone"`
		Save  string `json:"save"`
	}
	phoneInstallArgs struct {
		Phone string `json:"phone"`
		File  string `json:"file"`
		URL   string `json:"url"`
	}
)

func init() {
	registry = append(registry,
		tool{
			name: "phone_list", effect: reads, needs: "phone", args: noArgs{},
			def: `{"type":"function","function":{"name":"phone_list","description":"List the phones you may use: each one's slug, what it is for, whether it is running and who used it last. A phone is a real Android that keeps its apps and logins, and the owner can watch it and touch it.","parameters":{"type":"object","properties":{}}}}`,
			run: with(func(ctx context.Context, t *turn, _ noArgs) (string, error) {
				return t.phoneList(ctx)
			}),
		},
		tool{
			name: "phone_open", effect: repeats, needs: "phone", args: phoneOpenArgs{},
			def: `{"type":"function","function":{"name":"phone_open","description":"Open an app on a phone, or an address with the app that opens it, starting the phone if it is stopped (that takes up to a minute). Without app and url it lists the apps there are. It answers with the screen as text, what can be touched numbered, like [3] button \"OK\".","parameters":{"type":"object","properties":{"phone":{"type":"string","description":"the phone's slug, from phone_list"},"app":{"type":"string","description":"the app's package, like com.android.settings (optional)"},"url":{"type":"string","description":"an address, like https://example.com (optional)"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneOpenArgs) (string, error) {
				if a.App == "" && a.URL == "" {
					return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "apps"})
				}
				return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "open", App: a.App, URL: a.URL})
			}),
		},
		tool{
			name: "phone_read", effect: reads, needs: "phone", args: phoneArgs{},
			def: `{"type":"function","function":{"name":"phone_read","description":"Read what a phone's screen shows now, as text, what can be touched numbered. After the other phone tools you already get the screen: call this when something changed by itself, like a page that finished loading.","parameters":{"type":"object","properties":{"phone":{"type":"string"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneArgs) (string, error) {
				return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "read"})
			}),
		},
		tool{
			name: "phone_tap", effect: outside, needs: "phone", args: phoneTapArgs{},
			check: "phone_read shows the screen as it is now: read it to see whether the tap happened.",
			def:   `{"type":"function","function":{"name":"phone_tap","description":"Touch an element of the screen by its number: for [3] give ref 3, from the last screen you got. For what has no number, give x and y, a point in the pixels of the picture phone_see shows. With long it is held, as to open a menu. It answers with the screen as it is then.","parameters":{"type":"object","properties":{"phone":{"type":"string"},"ref":{"type":"integer","description":"the element's number"},"x":{"type":"integer","description":"instead of ref: pixels from the left (optional)"},"y":{"type":"integer","description":"instead of ref: pixels from the top (optional)"},"long":{"type":"boolean","description":"hold it (optional)"},"double":{"type":"boolean","description":"twice (optional)"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneTapArgs) (string, error) {
				return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "tap", Ref: a.Ref, X: a.X, Y: a.Y, Long: a.Long, Double: a.Double})
			}),
		},
		tool{
			name: "phone_type", effect: outside, needs: "phone", args: phoneTypeArgs{},
			check: "phone_read shows the screen as it is now: read it to see what the field has.",
			def:   `{"type":"function","function":{"name":"phone_type","description":"Type text on a phone. With ref, it touches that field first and replaces what it had; without, it types where the cursor is. Only letters without accents, digits and the signs of an English keyboard: write without accents or emoji. With enter, it presses Enter afterwards, to send a search or a form. Never type a password or a code you were not given. It answers with the screen as it is then.","parameters":{"type":"object","properties":{"phone":{"type":"string"},"ref":{"type":"integer","description":"the field's number (optional)"},"text":{"type":"string"},"enter":{"type":"boolean","description":"press Enter afterwards (optional)"}},"required":["phone","text"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneTypeArgs) (string, error) {
				return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "type", Ref: a.Ref, Text: a.Text, Enter: a.Enter})
			}),
		},
		tool{
			name: "phone_swipe", effect: outside, needs: "phone", args: phoneSwipeArgs{},
			check: "phone_read shows the screen as it is now.",
			def:   `{"type":"function","function":{"name":"phone_swipe","description":"Swipe a finger on a phone's screen: direction up to see what is below, down to see what is above (or pull down the notifications from the top), left and right for pages side by side. Or from x, y to x2, y2, in the pixels of the picture phone_see shows, to drag something. It answers with the screen as it is then.","parameters":{"type":"object","properties":{"phone":{"type":"string"},"direction":{"type":"string","enum":["up","down","left","right"]},"x":{"type":"integer","description":"instead of direction: where it starts (optional)"},"y":{"type":"integer"},"x2":{"type":"integer","description":"where it ends (optional)"},"y2":{"type":"integer"},"ms":{"type":"integer","description":"how long it takes, 300 if not given (optional)"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneSwipeArgs) (string, error) {
				return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "swipe", Direction: a.Direction, X: a.X, Y: a.Y, X2: a.X2, Y2: a.Y2, Ms: a.Ms})
			}),
		},
		tool{
			name: "phone_key", effect: outside, needs: "phone", args: phoneKeyArgs{},
			check: "phone_read shows the screen as it is now.",
			def:   `{"type":"function","function":{"name":"phone_key","description":"Press a key of a phone: back, home, recents (the open apps), enter, delete, tab, escape, space, up, down, left, right, power, volume_up, volume_down, menu, search, or a name like KEYCODE_CAMERA. It answers with the screen as it is then.","parameters":{"type":"object","properties":{"phone":{"type":"string"},"key":{"type":"string"},"times":{"type":"integer","description":"how many times, up to 20 (optional)"}},"required":["phone","key"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneKeyArgs) (string, error) {
				return t.phoneAct(ctx, a.Phone, phone.Action{Kind: "key", Key: a.Key, Times: a.Times})
			}),
		},
		tool{
			name: "phone_see", effect: reads, needs: "phone", args: phoneSeeArgs{},
			def: `{"type":"function","function":{"name":"phone_see","description":"See a phone's screen yourself, as a picture of what it shows now: like fs_see, it enters your conversation right after the results of this round of calls, and costs about 1,500 tokens in every later call. Use it when the text isn't enough: an image, a game, something without names. Points in it are the x and y that phone_tap and phone_swipe take. Your model must take images. With save, the picture also goes to the files, as a PNG.","parameters":{"type":"object","properties":{"phone":{"type":"string"},"save":{"type":"string","description":"a path in the files to save the picture to (optional)"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneSeeArgs) (string, error) {
				return t.phoneSee(ctx, a.Phone, a.Save)
			}),
		},
		tool{
			name: "phone_install", effect: outside, needs: "phone", args: phoneInstallArgs{},
			check: "phone_open with no app lists the apps there are: look for it there.",
			def:   `{"type":"function","function":{"name":"phone_install","description":"Install an app on a phone from an APK: one of the files, or one downloaded from an address. The phone has no Play Store: get the APK from the app's own site, or from a store of APKs. It answers with how the install went and the screen.","parameters":{"type":"object","properties":{"phone":{"type":"string"},"file":{"type":"string","description":"the path of an APK in the files (optional)"},"url":{"type":"string","description":"instead of file: the address of an APK (optional)"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneInstallArgs) (string, error) {
				return t.phoneInstall(ctx, a)
			}),
		},
		tool{
			name: "phone_close", effect: repeats, needs: "phone", args: phoneArgs{},
			def: `{"type":"function","function":{"name":"phone_close","description":"Stop a phone when you are done with it, which frees its server's memory. Its apps and logins are kept for the next time; a phone nobody uses stops by itself after 30 minutes.","parameters":{"type":"object","properties":{"phone":{"type":"string"}},"required":["phone"]}}}`,
			run: with(func(ctx context.Context, t *turn, a phoneArgs) (string, error) {
				if refused, err := t.myPhone(ctx, a.Phone); refused != "" || err != nil {
					return refused, err
				}
				if err := t.phones.Stop(ctx, a.Phone, "agent:"+t.agent); err != nil {
					return browsed(ctx, "", err)
				}
				return "ok, the phone stopped", nil
			}),
		},
	)
}

// myPhone tells whether the agent may use a phone, or what to tell the model.
func (t *turn) myPhone(ctx context.Context, slug string) (string, error) {
	if t.phones == nil {
		return "error: the phones aren't set up here", nil
	}
	mine, err := t.q.AgentPhones(ctx, t.agent)
	if err != nil {
		return "", err
	}
	if len(mine) == 0 {
		return "error: you may use no phone. The owner gives them on the Celulares page.", nil
	}
	for _, p := range mine {
		if p.Slug == slug {
			return "", nil
		}
	}
	return fmt.Sprintf("error: there is no phone %q that you may use. phone_list shows the ones you may.", slug), nil
}

func (t *turn) phoneList(ctx context.Context) (string, error) {
	if t.phones == nil {
		return "error: the phones aren't set up here", nil
	}
	mine, err := t.q.AgentPhones(ctx, t.agent)
	if err != nil {
		return "", err
	}
	if len(mine) == 0 {
		return "you may use no phone. The owner gives them on the Celulares page.", nil
	}
	var sb strings.Builder
	for _, row := range mine {
		fmt.Fprintf(&sb, "%s: %s", row.Slug, oneLine(row.Name))
		if d := oneLine(row.Description); d != "" {
			sb.WriteString(" - " + d)
		}
		fmt.Fprintf(&sb, " (Android, screen %dx%d)\n", row.Width, row.Height)
		s := t.phones.State(row.Slug)
		switch {
		case s.Booting:
			sb.WriteString("  starting\n")
		case !s.Running:
			sb.WriteString("  stopped: phone_open starts it, with its apps and logins\n")
		case caller.IsPerson(s.Driver):
			fmt.Fprintf(&sb, "  running, %s is using it now\n", caller.Named(s.Driver))
		case s.Driver == "agent:"+t.agent:
			sb.WriteString("  running, you used it last\n")
		case s.Driver != "":
			fmt.Fprintf(&sb, "  running, %s used it last\n", caller.Named(s.Driver))
		default:
			sb.WriteString("  running\n")
		}
	}
	return sb.String(), nil
}

func (t *turn) phoneAct(ctx context.Context, slug string, a phone.Action) (string, error) {
	if refused, err := t.myPhone(ctx, slug); refused != "" || err != nil {
		return refused, err
	}
	result, err := t.phones.Act(ctx, "agent:"+t.agent, slug, a)
	return browsed(ctx, result, err)
}

func (t *turn) phoneInstall(ctx context.Context, a phoneInstallArgs) (string, error) {
	if refused, err := t.myPhone(ctx, a.Phone); refused != "" || err != nil {
		return refused, err
	}
	action := phone.Action{Kind: "install", URL: a.URL}
	if a.File != "" {
		f, err := t.files.Media(ctx, a.File)
		var mistake files.Mistake
		if errors.As(err, &mistake) {
			return "error: " + err.Error(), nil
		} else if err != nil {
			return "", err
		}
		action.Content = f.Content
	}
	return t.phoneAct(ctx, a.Phone, action)
}

func (t *turn) phoneSee(ctx context.Context, slug, save string) (string, error) {
	if refused, err := t.myPhone(ctx, slug); refused != "" || err != nil {
		return refused, err
	}
	if t.look == nil {
		return "error: looking at pictures isn't set up", nil
	}
	shot, err := t.phones.Screenshot(ctx, slug, "agent:"+t.agent)
	if err != nil {
		return browsed(ctx, "", err)
	}
	out, err := t.show(ctx, "phone:"+slug, shot)
	if err != nil || save == "" {
		return out, err
	}
	version, err := t.files.Save(ctx, save, shot, "image/png")
	var mistake files.Mistake
	if errors.As(err, &mistake) {
		return out + "\nerror: it wasn't saved: " + err.Error(), nil
	} else if err != nil {
		return "", err
	}
	return out + fmt.Sprintf("\nsaved %d bytes in %s, version %s", len(shot), save, version), nil
}
