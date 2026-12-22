package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"nexus/internal/connection/ssh"
	"nexus/internal/connection/ssh/sshtest"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/llm"
)

func picture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: 40, B: uint8(y % 256), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fs_see puts an image in the agent's conversation: shrunk, kept apart from
// the messages, and sent after the results of its round, in a user message
// that also takes what comes next.
func TestSee(t *testing.T) {
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("fs_see", map[string]string{"path": "media/big.png"}),
			llm.Call("fs_see", map[string]string{"path": "files/notes.md"}),
			llm.Call("fs_see", map[string]string{"path": "media/small.png"}),
		),
		llm.Text("OK"), // the model is asked once whether it takes images, apart
		llm.Text(""),
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	store.Put(ctx, "media/big.png", files.File{Content: picture(t, 3136, 1000), Type: "image/png"})
	store.Put(ctx, "media/small.png", files.File{Content: picture(t, 40, 20), Type: "image/png"})
	store.Put(ctx, "files/notes.md", files.File{Content: []byte("notes")})
	addAgent(t, q, "ana")
	tell(t, q, "ana", "check the frames")
	fake.OnChat = func() {
		if len(fake.Requests()) == 1 { // while the model answers: it comes after the round of tools
			fake.OnChat = nil
			tell(t, q, "ana", "and be quick")
		}
	}
	turn1(t, r, "ana")

	reqs := fake.Requests()
	if len(reqs) != 3 || len(reqs[1].Messages) != 1 || !strings.Contains(string(reqs[1].Messages[0]), "data:image/jpeg;base64,/9j/") {
		t.Fatalf("%d requests; the second: %.200s", len(reqs), reqs[1].Messages)
	}
	var got []string
	for _, raw := range reqs[2].Messages {
		var r struct {
			Role    string
			Content json.RawMessage
		}
		var said string
		if json.Unmarshal(raw, &r) == nil && r.Role == "tool" && json.Unmarshal(r.Content, &said) == nil {
			got = append(got, said)
		}
	}
	if len(got) != 3 || got[0] != "ok, media/big.png is in your conversation now (1568x500, shrunk from 3136x1000): it comes right after the results of these calls, and stays" ||
		!strings.HasPrefix(got[1], "error: fs_see takes images") || !strings.Contains(got[2], "(40x20)") {
		t.Errorf("results: %q", got)
	}
	last := reqs[2].Messages[len(reqs[2].Messages)-1]
	var m struct {
		Role    string
		Content []struct {
			Type, Text string
			ImageURL   struct{ URL string } `json:"image_url"`
		}
	}
	if err := json.Unmarshal(last, &m); err != nil || m.Role != "user" || len(m.Content) != 5 {
		t.Fatalf("after the results: %.300s (%v)", last, err)
	}
	if m.Content[0].Text != "[Nexus] The image media/big.png, which you asked to see:" || m.Content[2].Text != "[Nexus] The image media/small.png, which you asked to see:" ||
		!strings.HasPrefix(m.Content[4].Text, "While you worked, more arrived.") || !strings.Contains(m.Content[4].Text, "and be quick") {
		t.Errorf("parts: %q, %q, %.80q", m.Content[0].Text, m.Content[2].Text, m.Content[4].Text)
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(m.Content[1].ImageURL.URL, "data:image/jpeg;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 1568 || cfg.Height != 500 {
		t.Errorf("the image sent: %+v, %v", cfg, err)
	}
	for _, m := range reqs[2].Messages {
		if strings.Contains(string(m), `"images"`) {
			t.Errorf("a result went with its images' names: %.200s", m)
		}
	}
	// What is saved names the images; the images are kept apart, once each.
	var named, inline int
	for _, body := range saved(t, pool) {
		if strings.Contains(body, `"images":[{"id":"`) {
			named++
		}
		if strings.Contains(body, "base64") {
			inline++
		}
	}
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM seen_images").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if named != 2 || inline != 0 || kept != 2 {
		t.Errorf("%d results name images, %d messages hold one, %d images kept; want 2, 0, 2", named, inline, kept)
	}

	// In the next turn the images are still there, byte for byte, so that the
	// provider's cache serves them.
	tell(t, q, "ana", "again")
	turn1(t, r, "ana")
	reqs = fake.Requests()
	n := len(reqs[2].Messages)
	if len(reqs) != 4 || len(reqs[3].Messages) < n || !bytes.Equal(reqs[3].Messages[n-1], last) {
		t.Errorf("the next turn sent other bytes for the images")
	}
	// An image that is no longer kept leaves a line in its place.
	if _, err := pool.Exec(ctx, "DELETE FROM seen_images"); err != nil {
		t.Fatal(err)
	}
	run := &run{q: db.New(pool)}
	out, err := run.expand(ctx, reqs[0].Messages)
	if err != nil || len(out) != len(reqs[0].Messages) {
		t.Fatalf("a conversation without images changed: %d of %d, %v", len(out), len(reqs[0].Messages), err)
	}
	gone, err := run.expand(ctx, []json.RawMessage{json.RawMessage(saved(t, pool)[2])})
	if err != nil || len(gone) != 2 || !strings.Contains(string(gone[1]), "is no longer kept") {
		t.Errorf("without the image: %.300s, %v", gone, err)
	}
}

// ssh_see puts images that are on a server in the conversation, with no copy
// in the files, several in a call.
func TestSSHSee(t *testing.T) {
	server := sshtest.New(t, "pw")
	server.Put("out/a.png", picture(t, 40, 20))
	server.Put("out/b.png", picture(t, 30, 30))
	server.Put("notes.txt", []byte("notes"))
	many := make([]string, seenAtOnce+1)
	for i := range many {
		many[i] = "out/a.png"
	}
	fake := &llm.Fake{Replies: []llm.Reply{
		llm.Calls(
			llm.Call("ssh_see", map[string]any{"connection": "box", "paths": []string{"out/a.png", "out/none.png", "notes.txt", "out/b.png"}}),
			llm.Call("ssh_see", map[string]any{"connection": "box", "paths": many}),
			llm.Call("ssh_see", map[string]any{"connection": "other", "paths": []string{"out/a.png"}}),
		),
		llm.Text("OK"), // the model is asked once whether it takes images, apart
		llm.Text(""),
	}}
	r, q, pool := setup(t, fake)
	store := &files.Memory{}
	r.Files = store
	addAgent(t, q, "ana")
	config, _ := json.Marshal(ssh.Config{Host: server.Host, Port: server.Port, User: "ana", Auth: "password"})
	saved, err := ssh.Kind{}.Setup(nil, config, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateConnection(ctx, db.CreateConnectionParams{Slug: "box", Kind: "ssh", Name: "Box", Config: saved.Config, Info: saved.Info, Secret: saved.Secret, AllAgents: true}); err != nil {
		t.Fatal(err)
	}
	send(t, q, "ana", "check the render")
	turn1(t, r, "ana")

	reqs := fake.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3", len(reqs))
	}
	var got []string
	for _, raw := range reqs[2].Messages {
		var m struct {
			Role    string
			Content json.RawMessage
		}
		var said string
		if json.Unmarshal(raw, &m) == nil && m.Role == "tool" && json.Unmarshal(m.Content, &said) == nil {
			got = append(got, said)
		}
	}
	if len(got) != 3 {
		t.Fatalf("results: %q", got)
	}
	lines := strings.Split(got[0], "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "ok, box:out/a.png is in your conversation now (40x20)") ||
		!strings.Contains(lines[1], "out/none.png wasn't read") || !strings.Contains(lines[2], "box:notes.txt can't be opened as an image") ||
		!strings.HasPrefix(lines[3], "ok, box:out/b.png is in your conversation now (30x30)") {
		t.Errorf("the images of a call: %q", lines)
	}
	if !strings.Contains(got[1], "give from 1 to 8 paths, and you gave 9") || !strings.Contains(got[2], `no SSH server "other"`) {
		t.Errorf("results: %q", got[1:])
	}
	last := string(reqs[2].Messages[len(reqs[2].Messages)-1])
	for _, want := range []string{"[Nexus] The image box:out/a.png, which you asked to see:", "[Nexus] The image box:out/b.png, which you asked to see:", "data:image/jpeg;base64,/9j/"} {
		if !strings.Contains(last, want) {
			t.Errorf("after the results there is no %q: %.300s", want, last)
		}
	}
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM seen_images").Scan(&kept); err != nil || kept != 2 {
		t.Errorf("%d images kept (%v), want 2", kept, err)
	}
	if list, _ := store.List(ctx, "", 10); len(list) != 0 {
		t.Errorf("files were written: %v", list)
	}
}

// film is a store whose one picture is another each time it is read, of the
// same size, until it ends.
type film struct {
	files.Memory
	read, frames int
}

func (f *film) Get(_ context.Context, _ string) (files.File, error) {
	frame := image.NewRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(frame, frame.Bounds(), image.NewUniform(color.Gray{uint8(20 * min(f.read, f.frames))}), image.Point{}, draw.Src)
	f.read++
	var b bytes.Buffer
	err := png.Encode(&b, frame)
	return files.File{Content: b.Bytes(), Type: "image/png"}, err
}

// Looking again at what changed isn't going in circles, though each look
// answers with the same words; at what stays as it was, it is.
func TestSeeAgain(t *testing.T) {
	for frames, stopped := range map[int]bool{10: false, 2: true} {
		fake := &llm.Fake{Replies: []llm.Reply{llm.Calls(llm.Call("fs_see", map[string]string{"path": "media/a.png"})), llm.Text("OK")}}
		for range 8 {
			fake.Replies = append(fake.Replies, llm.Calls(llm.Call("fs_see", map[string]string{"path": "media/a.png"})))
		}
		fake.Replies = append(fake.Replies, llm.Text(""), llm.Text(""))
		r, q, pool := setup(t, fake)
		r.Files = &film{frames: frames}
		addAgent(t, q, "ana")
		tell(t, q, "ana", "watch it")
		turn1(t, r, "ana")
		if status, reason := lastTurn(t, pool, "ana"); (status == "stopped") != stopped || stopped && !strings.Contains(reason, "same call 6 times") {
			t.Errorf("%d frames: %s, %s", frames, status, reason)
		}
	}
}
