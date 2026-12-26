package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"nexus/internal/browser"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/files"
)

// The tools of the browsers: real Chromes that keep their logins, which the
// agent drives on the page as text and a person watches and takes over.

// browserArgs are the arguments of the tools that act in a browser.
type (
	browserOpenArgs struct {
		Browser string `json:"browser"`
		URL     string `json:"url"`
		NewTab  bool   `json:"new_tab"`
	}
	browserReadArgs struct {
		Browser string `json:"browser"`
		Start   int    `json:"start"`
		WaitFor string `json:"wait_for"`
		Tab     int    `json:"tab"`
	}
	browserClickArgs struct {
		Browser string `json:"browser"`
		Ref     int    `json:"ref"`
		Double  bool   `json:"double"`
	}
	browserTypeArgs struct {
		Browser string `json:"browser"`
		Ref     int    `json:"ref"`
		Text    string `json:"text"`
		Enter   bool   `json:"enter"`
	}
	browserUploadArgs struct {
		Browser string `json:"browser"`
		Ref     int    `json:"ref"`
		Field   int    `json:"field"`
		File    string `json:"file"`
	}
	browserDownloadArgs struct {
		Browser  string `json:"browser"`
		File     string `json:"file"`
		Download int    `json:"download"`
	}
	browserKeyArgs struct {
		Browser string `json:"browser"`
		Key     string `json:"key"`
		Times   int    `json:"times"`
	}
	browserSeeArgs struct {
		Browser string `json:"browser"`
		Save    string `json:"save"`
	}
	browserAskArgs struct {
		Browser string `json:"browser"`
		Reason  string `json:"reason"`
		EventID string `json:"event_id"`
	}
	browserMouseArgs struct {
		Browser string      `json:"browser"`
		Strokes [][]float64 `json:"strokes"`
		Button  string      `json:"button"`
		Double  bool        `json:"double"`
	}
	browserSizeArgs struct {
		Browser string `json:"browser"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
		Mobile  bool   `json:"mobile"`
	}
	browserCloseArgs struct {
		Browser string `json:"browser"`
		Tab     int    `json:"tab"`
	}
)

func init() {
	registry = append(registry,
		tool{
			name: "browser_list", effect: reads, needs: "browser", args: noArgs{},
			def: `{"type":"function","function":{"name":"browser_list","description":"List the browsers you may use: each one's slug, what it is for, whether it is open, its tabs and who is using each. A browser is a real Chrome that keeps its logins between uses. You work in a tab of your own: other agents may use the same browser at once in theirs, with the same logins, so don't sign out of an account. The owner can watch your tab and take it over.","parameters":{"type":"object","properties":{}}}}`,
			run: with(func(ctx context.Context, t *turn, _ noArgs) (string, error) {
				return t.browserList(ctx)
			}),
		},
		tool{
			name: "browser_open", effect: repeats, needs: "browser", args: browserOpenArgs{},
			def: `{"type":"function","function":{"name":"browser_open","description":"Open a URL in a browser, starting it if it is closed, and get the page as text with its elements numbered, like [7] button \"Entrar\". Use it for pages that need a login, clicks, forms or JavaScript; to just read a public page, web_fetch is cheaper. It waits up to 30 seconds for the page. It opens in your tab, and gives you one if you have none. It doesn't reach the local network.","parameters":{"type":"object","properties":{"browser":{"type":"string","description":"the browser's slug, from browser_list"},"url":{"type":"string","description":"a URL starting with http:// or https://, or: back, forward, reload"},"new_tab":{"type":"boolean","description":"open it in a new tab, which becomes yours, instead of the one you are in (optional)"}},"required":["browser","url"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserOpenArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "open", URL: a.URL, NewTab: a.NewTab})
			}),
		},
		tool{
			name: "browser_read", effect: reads, needs: "browser", args: browserReadArgs{},
			def: `{"type":"function","function":{"name":"browser_read","description":"Read the page your tab of a browser is on now, as text with its elements numbered, 20000 characters at a time. Use it to read on with start, to wait for something with wait_for, or to go to another tab that nobody is using. After browser_open, browser_click, browser_type and browser_key you already get the page: don't call this just to check.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"start":{"type":"integer","description":"the character to start from, to read on (optional)"},"wait_for":{"type":"string","description":"a text to wait for on the page, up to 30 seconds (optional)"},"tab":{"type":"integer","description":"the number of the tab to go to (optional)"}},"required":["browser"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserReadArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "read", Start: a.Start, WaitFor: a.WaitFor, Tab: a.Tab})
			}),
		},
		tool{
			name: "browser_click", effect: outside, needs: "browser", args: browserClickArgs{},
			check: "browser_read shows the page as it is now: read it to see whether the click happened.",
			def:   `{"type":"function","function":{"name":"browser_click","description":"Click an element of the page by its number: for [7] give ref 7. Use the numbers of the last page you got. It scrolls to the element, clicks, waits for the page to settle and answers with the page as it is then; an element that is new since the page you had is marked with *.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"ref":{"type":"integer","description":"the element's number"},"double":{"type":"boolean","description":"double click (optional)"}},"required":["browser","ref"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserClickArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "click", Ref: a.Ref, Double: a.Double})
			}),
		},
		tool{
			name: "browser_type", effect: outside, needs: "browser", args: browserTypeArgs{},
			check: "browser_read shows the page as it is now: read it to see what the field has.",
			def:   `{"type":"function","function":{"name":"browser_type","description":"Fill a field of the page by its number, replacing what it had. It types key by key, as a person does, so masks like money or phone run. For a list of choices, text is the choice to pick; for a date, the date as the page shows it, like 10/06/2003. With enter, it presses Enter afterwards, to send a search or a form. Never type a password or a code you were not given: to have the owner type one, use browser_ask. It answers with the page as it is then.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"ref":{"type":"integer","description":"the field's number"},"text":{"type":"string"},"enter":{"type":"boolean","description":"press Enter afterwards (optional)"}},"required":["browser","ref","text"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserTypeArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "type", Ref: a.Ref, Text: a.Text, Enter: a.Enter})
			}),
		},
		tool{
			name: "browser_upload", effect: outside, needs: "browser", args: browserUploadArgs{},
			check: "browser_read shows the page as it is now: read it to see whether the page shows the file.",
			def:   `{"type":"function","function":{"name":"browser_upload","description":"Put a file of the files in a file field of the page, as if it had been chosen on a computer: a résumé in a job application, a photo, a document, a long video. ref is the number of the field, or of the button or link that chooses the file, which is clicked, and the file goes in the field the page opens; without ref, it goes in the one file field of the page, even a hidden one, or in the one that field says when there are more. Up to 300 MB. It answers with the page as it is then.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"ref":{"type":"integer","description":"the number of the file field or of its button (optional: without it, the one file field of the page)"},"field":{"type":"integer","description":"without ref, which file field of the page, from 1, as the answer lists them when there are several (optional)"},"file":{"type":"string","description":"the path of a file in the files, like files/cv/curriculo.pdf"}},"required":["browser","file"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserUploadArgs) (string, error) {
				return t.browserUpload(ctx, a)
			}),
		},
		tool{
			name: "browser_download", effect: repeats, needs: "browser", args: browserDownloadArgs{},
			def: `{"type":"function","function":{"name":"browser_download","description":"Take to the files a file that the page downloaded: click what downloads it first (a button like Baixar), and then call this. It takes the last download of your tab that you didn't take yet: it waits 15 seconds for one to begin, and up to a minute for it to be whole. The answer says its number, its name and when it began: see that it is the one you want. From the files you can send it, look at it or copy it to a server. Up to 300 MB. What a page downloads is kept only for a few hours, and until the browser closes.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"file":{"type":"string","description":"where it goes in the files: a path, like files/videos/abertura.mp4, which replaces the file there, or a folder ending in /, like files/videos/, where it keeps its own name and replaces none"},"download":{"type":"integer","description":"the number of a download, as the page's text lists them (optional: without it, the last one you didn't take yet)"}},"required":["browser","file"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserDownloadArgs) (string, error) {
				if refused, err := t.mine(ctx, a.Browser); refused != "" || err != nil {
					return refused, err
				}
				out, err := t.browsers.SaveDownload(ctx, "agent:"+t.agent, a.Browser, a.Download, a.File, t.files)
				return browsed(ctx, out, err)
			}),
		},
		tool{
			name: "browser_key", effect: outside, needs: "browser", args: browserKeyArgs{},
			check: "browser_read shows the page as it is now.",
			def:   `{"type":"function","function":{"name":"browser_key","description":"Press a key on the page: Enter, Escape, Tab, Backspace, Delete, Space, ArrowDown, ArrowUp, ArrowLeft, ArrowRight, PageDown, PageUp, Home, End, or a combination like Control+a. PageDown and PageUp scroll. While the page shows a dialog (alert or confirm), Enter accepts it and Escape dismisses it. It answers with the page as it is then.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"key":{"type":"string"},"times":{"type":"integer","description":"how many times, up to 20 (optional)"}},"required":["browser","key"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserKeyArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "key", Key: a.Key, Times: a.Times})
			}),
		},
		tool{
			name: "browser_mouse", effect: outside, needs: "browser", args: browserMouseArgs{},
			check: "browser_see shows the page as it is now: look at it to see what the mouse did.",
			def:   `{"type":"function","function":{"name":"browser_mouse","description":"Use the mouse at points of the page's picture, for what has no number: a canvas to draw on, a map, a slider, something to drag. Points are in pixels of the picture that browser_see shows, x from the left and y from the top (1280 by 800, or the size you gave with browser_size): look at the page with browser_see first, to know where things are. strokes is a list of strokes, and each stroke a list of numbers x1, y1, x2, y2, ...: a stroke of one point clicks there; one of more points presses the button at the first, goes through the others and lets go at the last, which draws a line or drags. Many strokes in one call draw a whole figure: up to 60 strokes and 4000 points a call. With button none nothing is pressed and the mouse only goes over the points, to open what opens on hover. For an element with a number, browser_click is surer. It answers with the page as text, which doesn't tell what was drawn: browser_see does.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"strokes":{"type":"array","description":"like [[640,400]] to click at one point, or [[100,100,300,100,300,250],[150,300,200,340]] for two lines","items":{"type":"array","items":{"type":"number"}}},"button":{"type":"string","enum":["left","right","none"],"description":"left if not given (optional)"},"double":{"type":"boolean","description":"double click, for strokes of one point (optional)"}},"required":["browser","strokes"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserMouseArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "mouse", Strokes: a.Strokes, Button: a.Button, Double: a.Double})
			}),
		},
		tool{
			name: "browser_see", effect: reads, needs: "browser", args: browserSeeArgs{},
			def: `{"type":"function","function":{"name":"browser_see","description":"See the page your tab of a browser is on yourself, as a picture of what it shows now (1280x800, or the size you gave it with browser_size): like fs_see, it enters your conversation right after the results of this round of calls, and costs about 1,500 tokens in every later call. Use it when the text of the page isn't enough: an image, a chart, a map, how something looks. To act on the page you need its text and numbers, not this. Your model must take images. With save, the picture also goes to the files, as a JPEG, to send to someone.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"save":{"type":"string","description":"a path in the files to save the picture to (optional)"}},"required":["browser"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserSeeArgs) (string, error) {
				return t.browserSee(ctx, a.Browser, a.Save)
			}),
		},
		tool{
			name: "browser_ask", effect: repeats, needs: "browser", args: browserAskArgs{},
			def: `{"type":"function","function":{"name":"browser_ask","description":"Ask the owner to do in the browser what you can't or mustn't: log in, type a password or a code that arrives on their phone, solve a captcha, confirm a payment. The owner is told, sees your tab live and takes the mouse and keyboard; the tab waits for them, and nobody else uses it. Don't wait and don't try again: end your turn. When they finish you get an event browser.<slug>.returned directed to you: read the page with browser_read then; if they refuse, browser.<slug>.declined.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"reason":{"type":"string","description":"what the owner must do, in their language, like: Entrar na conta do banco e digitar o código do SMS"},"event_id":{"type":"string","description":"one of your events that depends on this: it is set aside as pending for you (optional)"}},"required":["browser","reason"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserAskArgs) (string, error) {
				return t.browserAsk(ctx, a)
			}),
		},
		tool{
			name: "browser_size", effect: repeats, needs: "browser", args: browserSizeArgs{},
			def: `{"type":"function","function":{"name":"browser_size","description":"Give the page of your tab another size, to see a site as its visitors do: 390 by 844 with mobile true is a phone (touch, and the site is told it is a phone), 820 by 1180 a tablet, 1280 by 800 a computer, which is what a tab starts with. The page is loaded again at that size, and you get it as text; browser_see then shows it at that size. The size stays with the tab.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"width":{"type":"integer","description":"in pixels, from 240 to 1920"},"height":{"type":"integer","description":"in pixels, from 240 to 2400"},"mobile":{"type":"boolean","description":"as on a phone (optional)"}},"required":["browser","width","height"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserSizeArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "size", Width: a.Width, Height: a.Height, Mobile: a.Mobile})
			}),
		},
		tool{
			name: "browser_close", effect: repeats, needs: "browser", args: browserCloseArgs{},
			def: `{"type":"function","function":{"name":"browser_close","description":"Close a tab of a browser, when you are done with it, or the whole browser if nobody else is in it: it frees memory. The logins are kept for the next time.","parameters":{"type":"object","properties":{"browser":{"type":"string"},"tab":{"type":"integer","description":"the tab's number; without it, the whole browser (optional)"}},"required":["browser"]}}}`,
			run: with(func(ctx context.Context, t *turn, a browserCloseArgs) (string, error) {
				return t.browserAct(ctx, a.Browser, browser.Action{Kind: "close", Tab: a.Tab})
			}),
		},
	)
}

// browsed turns what went wrong in a browser into what the model is told:
// its own mistakes, and the browser's troubles, are part of the result.
func browsed(ctx context.Context, result string, err error) (string, error) {
	if err == nil || ctx.Err() != nil {
		return result, err
	}
	return "error: " + clean(err.Error()), nil
}

// mine returns a browser the agent may use, or what to tell the model.
func (t *turn) mine(ctx context.Context, slug string) (string, error) {
	if t.browsers == nil {
		return "error: the browsers aren't set up here", nil
	}
	mine, err := t.q.AgentBrowsers(ctx, t.agent)
	if err != nil {
		return "", err
	}
	if len(mine) == 0 {
		return "error: you may use no browser. The owner gives them on the Navegadores page.", nil
	}
	for _, b := range mine {
		if b.Slug == slug {
			return "", nil
		}
	}
	return fmt.Sprintf("error: there is no browser %q that you may use. browser_list shows the ones you may.", slug), nil
}

func (t *turn) browserList(ctx context.Context) (string, error) {
	if t.browsers == nil {
		return "error: the browsers aren't set up here", nil
	}
	mine, err := t.q.AgentBrowsers(ctx, t.agent)
	if err != nil {
		return "", err
	}
	if len(mine) == 0 {
		return "you may use no browser. The owner gives them on the Navegadores page.", nil
	}
	watchers, err := t.q.ListBrowserWatchers(ctx)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, row := range mine {
		fmt.Fprintf(&sb, "%s: %s", row.Slug, oneLine(row.Name))
		if d := oneLine(row.Description); d != "" {
			sb.WriteString(" - " + d)
		}
		if row.KeepOpen {
			sb.WriteString(" (it stays open always)")
		}
		for _, w := range watchers {
			if w.BrowserSlug == row.Slug && w.Enabled {
				fmt.Fprintf(&sb, "\n  watcher %s: a script in the pages of %s that creates events browser.%s.watch.%s", w.Slug, short(w.Url, 80), row.Slug, w.Slug)
			}
		}
		b := t.browsers.Get(row.Slug)
		if b == nil {
			sb.WriteString("\n  closed: browser_open starts it, with its logins\n")
			continue
		}
		sb.WriteString("\n  open\n")
		me := "agent:" + t.agent
		for _, tab := range b.State().Tabs {
			in := "free"
			switch {
			case tab.Driver == me:
				in = "you are using it"
			case tab.Driver != "":
				in = caller.Named(tab.Driver) + " is using it"
			case tab.Request != "":
				in = tab.Waiting + " waits for the owner in it"
			case tab.Agent == t.agent:
				in = "yours"
			case tab.Agent != "":
				in = "free, " + tab.Agent + " used it last"
			}
			fmt.Fprintf(&sb, "  tab %d: %s (%s), %s\n", tab.N, oneLine(tab.Title), short(tab.URL, 120), in)
		}
	}
	fmt.Fprintf(&sb, "Each browser has at most %d tabs; one closes by itself when nobody uses it, unless it stays open always. "+
		"To be told when something happens on a page, without looking again and again, give the browser a watcher: GET /api/docs, under Browsers, says how.\n", browser.MaxTabs)
	return sb.String(), nil
}

func (t *turn) browserAct(ctx context.Context, slug string, a browser.Action) (string, error) {
	if refused, err := t.mine(ctx, slug); refused != "" || err != nil {
		return refused, err
	}
	result, err := t.browsers.Act(ctx, "agent:"+t.agent, slug, a)
	return browsed(ctx, result, err)
}

func (t *turn) browserUpload(ctx context.Context, a browserUploadArgs) (string, error) {
	if refused, err := t.mine(ctx, a.Browser); refused != "" || err != nil {
		return refused, err
	}
	f, err := t.files.Open(ctx, a.File)
	var mistake files.Mistake
	if errors.As(err, &mistake) {
		return "error: " + err.Error(), nil
	} else if err != nil {
		return "", err
	}
	defer f.Close()
	return t.browserAct(ctx, a.Browser, browser.Action{Kind: "upload", Ref: a.Ref, Field: a.Field, File: a.File, Content: f, Size: f.Size})
}

func (t *turn) browserSee(ctx context.Context, slug, save string) (string, error) {
	if refused, err := t.mine(ctx, slug); refused != "" || err != nil {
		return refused, err
	}
	if t.look == nil {
		return "error: looking at pictures isn't set up", nil
	}
	b := t.browsers.Get(slug)
	if b == nil {
		return "error: the browser is closed: open a page with browser_open first", nil
	}
	shot, err := b.Screenshot(ctx, "agent:"+t.agent, 0)
	if err != nil {
		return browsed(ctx, "", err)
	}
	out, err := t.show(ctx, "browser:"+slug, shot)
	if err != nil || save == "" {
		return out, err
	}
	version, err := t.files.Save(ctx, save, shot, "image/jpeg")
	var mistake files.Mistake
	if errors.As(err, &mistake) {
		return out + "\nerror: it wasn't saved: " + err.Error(), nil
	} else if err != nil {
		return "", err
	}
	return out + fmt.Sprintf("\nsaved %d bytes in %s, version %s", len(shot), save, version), nil
}

func (t *turn) browserAsk(ctx context.Context, a browserAskArgs) (string, error) {
	if refused, err := t.mine(ctx, a.Browser); refused != "" || err != nil {
		return refused, err
	}
	out, err := t.browsers.Ask(ctx, t.agent, a.Browser, clean(a.Reason), t.parents)
	if err != nil {
		return browsed(ctx, "", err)
	}
	if a.EventID != "" {
		reason := "waiting for the owner in the browser " + a.Browser + ": " + clean(a.Reason)
		n, err := t.q.SetDelivery(ctx, db.SetDeliveryParams{EventID: clean(a.EventID), Agent: t.agent, Status: "pending", Reason: &reason})
		if err != nil {
			return "", err
		}
		if n == 0 {
			out += fmt.Sprintf(" Event %q is not yours, so it wasn't set aside.", a.EventID)
		}
	}
	return out, nil
}
