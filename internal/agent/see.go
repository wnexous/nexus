package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	pathpkg "path"
	"slices"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/llm"
)

const (
	// seenSide is the longest side of an image in a conversation, in
	// pixels: a larger one is shrunk. Models see no more detail past it.
	seenSide = 1568
	// seenPixels is the largest image fs_see opens, before shrinking.
	seenPixels = 60_000_000
	// seenCost is what an image counts for in the size of a session, in
	// bytes, as if it were text: some 1,500 tokens.
	seenCost = 6000
)

// seenImage names an image of a conversation: its id in seen_images, and
// the file it came from.
type seenImage struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// viewable are the images fs_see takes.
var viewable = []string{"image/jpeg", "image/png", "image/gif", "image/webp"}

// see puts an image of the files in the agent's conversation: fs_look only
// tells about an image, and an agent that works on images must see them, to
// compare one with another and to look again. The image is shrunk and kept
// apart; the result of the call names it, and it goes to the model right
// after the results of the round.
func (t *turn) see(ctx context.Context, path string) (string, error) {
	if t.look == nil {
		return "error: looking at files isn't set up", nil
	}
	f, err := t.files.Media(ctx, path)
	if err != nil {
		return "", err
	}
	mediaType, _, _ := strings.Cut(f.Type, ";")
	if !slices.Contains(viewable, mediaType) {
		return fmt.Sprintf("error: fs_see takes images (JPEG, PNG, GIF, WebP), and %s is %s. For a PDF, use fs_look", path, f.Type), nil
	}
	return t.show(ctx, path, f.Content)
}

// seenAtOnce is how many images of a server one call of ssh_see takes.
const seenAtOnce = 8

// sshSee puts images that are on an SSH server in the agent's conversation,
// without a copy in the files: work on images is mostly done on a server,
// and to look at each step there took two calls for every image.
func (t *turn) sshSee(ctx context.Context, slug string, paths []string) (string, error) {
	if t.look == nil {
		return "error: looking at files isn't set up", nil
	}
	if len(paths) == 0 || len(paths) > seenAtOnce {
		return fmt.Sprintf("error: give from 1 to %d paths, and you gave %d: see the others in another call", seenAtOnce, len(paths)), nil
	}
	s, err := t.server(ctx, slug)
	if err != nil || s == nil {
		return fmt.Sprintf("error: there is no SSH server %q that you may use", slug), err
	}
	var out []string
	for _, path := range paths {
		data, r, err := ssh.Download(ctx, *s, path, files.MaxMedia)
		if err := t.learned(s, r.Info); err != nil {
			return "", err
		}
		switch {
		case err != nil && ctx.Err() != nil:
			return "", ctx.Err()
		case err != nil:
			out = append(out, "error: "+path+": "+err.Error())
			continue
		case r.ExitCode != 0:
			out = append(out, "error: "+path+" wasn't read: "+string(llm.JSON(r)))
			continue
		}
		result, err := t.show(ctx, slug+":"+path, data)
		if err != nil {
			return "", err
		}
		out = append(out, result)
	}
	return strings.Join(out, "\n"), nil
}

// show shrinks an image, keeps it and names it in the result of the call
// under way. name is what the agent knows it by.
func (t *turn) show(ctx context.Context, name string, data []byte) (string, error) {
	small, w, h, was, err := shrink(data)
	if err != nil {
		return "error: " + name + " can't be opened as an image (JPEG, PNG, GIF or WebP): " + clean(err.Error()), nil
	}
	if !t.sees {
		// Once in a turn: an image that the model doesn't take would stay in
		// the conversation and break every call after it.
		if _, err := t.look(ctx, "Answer with the single word OK.", "image/jpeg", pathpkg.Base(name), small); err != nil {
			if ctx.Err() != nil {
				return "", err
			}
			return "error: your model didn't take the image, so nothing entered your conversation: " + clean(err.Error()), nil
		}
		t.sees = true
	}
	sum := sha256.Sum256(small)
	id := hex.EncodeToString(sum[:])
	if err := t.q.KeepImage(ctx, db.KeepImageParams{ID: id, Data: small, Width: int32(w), Height: int32(h)}); err != nil {
		return "", err
	}
	t.seen = append(t.seen, seenImage{ID: id, Path: name})
	size := fmt.Sprintf("%dx%d", w, h)
	if was != size {
		size += ", shrunk from " + was
	}
	return fmt.Sprintf("ok, %s is in your conversation now (%s): it comes right after the results of these calls, and stays", name, size), nil
}

// shrink decodes an image and gives it back as a JPEG whose longest side is
// at most seenSide, over white where it is transparent. was is its size as
// it came.
func shrink(data []byte) (small []byte, w, h int, was string, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, "", err
	}
	was = fmt.Sprintf("%dx%d", cfg.Width, cfg.Height)
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > seenPixels {
		return nil, 0, 0, was, fmt.Errorf("it has %s pixels, more than Nexus opens", was)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, was, err
	}
	w, h = cfg.Width, cfg.Height
	if long := max(w, h); long > seenSide {
		w, h = max(w*seenSide/long, 1), max(h*seenSide/long, 1)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, 0, 0, was, err
	}
	return buf.Bytes(), w, h, was, nil
}

// result is the message of a call's result, with the images the call put
// in the conversation, if any.
func (run *run) result(id, text string) json.RawMessage {
	seen := run.t.seen
	run.t.seen = nil
	if len(seen) == 0 {
		return llm.ToolResult(id, text)
	}
	return llm.JSON(struct {
		Role       string      `json:"role"`
		ToolCallID string      `json:"tool_call_id"`
		Content    string      `json:"content"`
		Images     []seenImage `json:"images"`
	}{"tool", id, text, seen})
}

// imagesOf are the images a saved message names.
func imagesOf(message json.RawMessage) []seenImage {
	if !bytes.Contains(message, []byte(`"images":[`)) {
		return nil
	}
	var m struct {
		Role   string      `json:"role"`
		Images []seenImage `json:"images"`
	}
	if json.Unmarshal(message, &m) != nil || m.Role != "tool" {
		return nil
	}
	return m.Images
}

// cost is what a saved message counts for in the size of its session.
func cost(message json.RawMessage) int {
	return len(message) + seenCost*len(imagesOf(message))
}

// expand puts the images in a conversation that is about to go to a model:
// the results that name images go as plain results, and the images follow
// them in a user message, which is how every provider takes one. A user
// message that comes next is joined to it, since some providers refuse two
// in a row. The same conversation always gives the same bytes.
func (run *run) expand(ctx context.Context, messages []json.RawMessage) ([]json.RawMessage, error) {
	var ids []string
	for _, m := range messages {
		for _, i := range imagesOf(m) {
			if _, ok := run.images[i.ID]; !ok && !slices.Contains(ids, i.ID) {
				ids = append(ids, i.ID)
			}
		}
	}
	if len(ids) > 0 {
		rows, err := run.q.SeenImages(ctx, ids)
		if err != nil {
			return nil, err
		}
		if run.images == nil {
			run.images = map[string]string{}
		}
		for _, id := range ids {
			run.images[id] = "" // not kept any more
		}
		for _, r := range rows {
			run.images[r.ID] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(r.Data)
		}
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	out := make([]json.RawMessage, 0, len(messages))
	var parts []any // the images waiting for the results of their round to end
	flush := func() {
		if len(parts) > 0 {
			out = append(out, llm.JSON(map[string]any{"role": "user", "content": parts}))
			parts = nil
		}
	}
	for _, raw := range messages {
		var m struct {
			Role       string          `json:"role"`
			ToolCallID string          `json:"tool_call_id"`
			Content    json.RawMessage `json:"content"`
		}
		seen := imagesOf(raw)
		if len(seen) > 0 && json.Unmarshal(raw, &m) == nil {
			var said string
			json.Unmarshal(m.Content, &said)
			out = append(out, llm.ToolResult(m.ToolCallID, said))
			for _, i := range seen {
				if url := run.images[i.ID]; url != "" {
					parts = append(parts, text(nexus+"The image "+i.Path+", which you asked to see:"),
						map[string]any{"type": "image_url", "image_url": map[string]string{"url": url}})
				} else {
					parts = append(parts, text(nexus+"The image "+i.Path+", which you saw here, is no longer kept: see it again if you need it."))
				}
			}
			continue
		}
		if len(parts) > 0 && json.Unmarshal(raw, &m) == nil {
			switch m.Role {
			case "tool":
				out = append(out, raw) // another result of the same round
				continue
			case "user":
				var said string
				var more []any
				if json.Unmarshal(m.Content, &said) == nil {
					parts = append(parts, text(said))
				} else if json.Unmarshal(m.Content, &more) == nil {
					parts = append(parts, more...)
				}
				flush()
				continue
			}
		}
		flush()
		out = append(out, raw)
	}
	flush()
	return out, nil
}
