package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	pathpkg "path"
	"strings"
	"time"

	"nexus/internal/files"
	"nexus/internal/web"
)

const (
	// MaxImport is the most files a skill brings from GitHub.
	MaxImport = 200
	// MaxImportSize is the most bytes of all files of a skill from GitHub.
	MaxImportSize = 50 << 20
)

// GitHubAPI is GitHub's API; tests may change it.
var GitHubAPI = "https://api.github.com"

// source is a folder of a repository on GitHub.
type source struct{ owner, repo, ref, dir string }

// parseGitHub reads URLs like github.com/<owner>/<repo>/tree/<ref>/<folder>,
// or of the folder's SKILL.md (blob/<ref>/<folder>/SKILL.md), or of a
// repository with its SKILL.md at the top.
func parseGitHub(raw string) (source, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	bad := fmt.Errorf("the url is a folder of a repository on GitHub, like https://github.com/anthropics/skills/tree/main/skills/pdf")
	if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
		return source{}, bad
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return source{}, bad
	}
	s := source{owner: parts[0], repo: strings.TrimSuffix(parts[1], ".git")}
	if len(parts) >= 4 && (parts[2] == "tree" || parts[2] == "blob") {
		s.ref, s.dir = parts[3], strings.Join(parts[4:], "/")
		if parts[2] == "blob" {
			if pathpkg.Base(s.dir) != "SKILL.md" {
				return source{}, bad
			}
			s.dir = pathpkg.Dir(s.dir)
		}
	} else if len(parts) != 2 {
		return source{}, bad
	}
	if s.dir == "." {
		s.dir = ""
	}
	return s, nil
}

type entry struct {
	Path        string `json:"path"`
	Type        string `json:"type"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"download_url"`
}

func get(ctx context.Context, rawURL string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "skills-import/0.1")
	resp, err := web.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct{ Message string }
		json.Unmarshal(data, &e)
		return nil, fmt.Errorf("GitHub answered %s: %s", resp.Status, strings.TrimSpace(e.Message))
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("a file has more than %d bytes", max)
	}
	return data, nil
}

// walk lists the files of a folder of the repository, and of its folders.
func (s source) walk(ctx context.Context, dir string, out *[]entry) error {
	u := fmt.Sprintf("%s/repos/%s/%s/contents/%s", GitHubAPI, url.PathEscape(s.owner), url.PathEscape(s.repo), dir)
	if s.ref != "" {
		u += "?ref=" + url.QueryEscape(s.ref)
	}
	data, err := get(ctx, u, 10<<20)
	if err != nil {
		return err
	}
	var list []entry
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("%s isn't a folder", cmpOr(dir, "the top"))
	}
	for _, e := range list {
		switch e.Type {
		case "file":
			if len(*out) == MaxImport {
				return fmt.Errorf("the skill has more than %d files", MaxImport)
			}
			*out = append(*out, e)
		case "dir":
			if err := s.walk(ctx, e.Path, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Import copies a skill from a folder of a repository on GitHub, with all its
// files, to skills/<name>/. Without a name, it is the one in its SKILL.md or
// the folder's. It doesn't replace a skill that exists.
func Import(ctx context.Context, f files.Files, rawURL, name string) (Skill, error) {
	src, err := parseGitHub(rawURL)
	if err != nil {
		return Skill{}, files.Mistakef("%v", err)
	}
	var all []entry
	if err := src.walk(ctx, src.dir, &all); err != nil {
		return Skill{}, files.Mistakef("%v", err)
	}
	prefix := strings.TrimPrefix(src.dir+"/", "/")
	var skillMD *entry
	var total int64
	for i, e := range all {
		total += e.Size
		if e.Path == prefix+"SKILL.md" {
			skillMD = &all[i]
		}
	}
	if skillMD == nil {
		return Skill{}, files.Mistakef("there is no SKILL.md in that folder")
	}
	if total > MaxImportSize {
		return Skill{}, files.Mistakef("the skill has %d bytes, more than %d", total, MaxImportSize)
	}
	content, err := get(ctx, skillMD.DownloadURL, files.MaxSize)
	if err != nil {
		return Skill{}, files.Mistakef("%v", err)
	}
	title, description := Parse(string(content))
	if name == "" {
		name = strings.ToLower(title)
		if !Name.MatchString(name) {
			name = strings.ToLower(pathpkg.Base("/" + cmpOr(src.dir, src.repo)))
		}
	}
	if !Name.MatchString(name) {
		return Skill{}, files.Mistakef("give the skill a name of lowercase letters, digits and -, up to 64")
	}
	if existing, err := f.Store.List(ctx, Dir+name+"/", 1); err != nil {
		return Skill{}, err
	} else if len(existing) > 0 {
		return Skill{}, files.Mistakef("there is already a skill %s: delete it first, or give another name", name)
	}
	for _, e := range all {
		data := content
		if e.Path != skillMD.Path {
			if data, err = get(ctx, e.DownloadURL, files.MaxMedia); err != nil {
				return Skill{}, files.Mistakef("%s: %v", e.Path, err)
			}
		}
		path := Dir + name + "/" + strings.TrimPrefix(e.Path, prefix)
		if _, err := f.Save(ctx, path, data, files.TypeOf(path, data)); err != nil {
			return Skill{}, err
		}
	}
	return Skill{Name: name, Description: description, Files: len(all), Modified: time.Now()}, nil
}
