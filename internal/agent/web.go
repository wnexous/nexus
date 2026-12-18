package agent

import (
	"cmp"
	"context"
	"fmt"

	"nexus/internal/files"
	"nexus/internal/web"
)

// maxPage is how many characters of a page the model sees at a time.
const maxPage = 20_000

// fetch opens a URL as text, from a character on, or saves it to the files.
func (t *turn) fetch(ctx context.Context, url string, start int, save string) (string, error) {
	page, err := web.Fetch(ctx, url, save != "")
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "error: " + err.Error(), nil
	}
	head := fmt.Sprintf("url: %s\nstatus: %d\ntype: %s\n", page.URL, page.Status, page.Type)
	if save != "" {
		version, err := t.files.Save(ctx, save, page.Data, cmp.Or(files.TypeOf(save, page.Data), page.Type))
		if err != nil {
			return t.file("", err)
		}
		return head + fmt.Sprintf("saved %d bytes in %s, version %s", len(page.Data), save, version), nil
	}
	if page.Title != "" {
		head += "title: " + page.Title + "\n"
	}
	runes := []rune(page.Text)
	if start < 0 || (start > 0 && start >= len(runes)) {
		return head + fmt.Sprintf("error: start is past the end: the text has %d characters", len(runes)), nil
	}
	end := min(start+maxPage, len(runes))
	text := string(runes[start:end])
	head += fmt.Sprintf("characters %d to %d of %d\n\n", start, end, len(runes))
	if end < len(runes) {
		text += fmt.Sprintf("\n\n[... %d more characters: call again with start %d]", len(runes)-end, end)
	}
	return head + text, nil
}
