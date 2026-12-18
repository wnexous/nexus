// Package index keeps an index of what the files say, beside them, so that
// agents and people find a file by what it says, not only by its path. The
// files stay the truth: the index is made from them, and can be made again.
package index

import (
	"path"
	"strings"
	"unicode/utf8"
)

const (
	// A passage aims at target characters, and never passes most; one under
	// least joins its neighbour.
	target, most, least = 1200, 1800, 200
	// MaxChunks is how many passages a file may have: the rest is left out.
	MaxChunks = 500
	// MaxText is the largest text file that is indexed, in bytes.
	MaxText = 1 << 20
	// maxData is the largest file of data, like JSON or CSV, that is
	// indexed: a bigger one is data, not knowledge.
	maxData = 20_000
)

// Chunk is a passage of a file: its lines, and above it where it is.
type Chunk struct {
	Seq         int
	First, Last int    // its lines, from 1
	Header      string // the file's path, its title and the headings above the passage
	Body        string
}

// Skip tells why a file is left out of the index, or "" if it isn't.
func Skip(name string, size int, content []byte) string {
	base := strings.ToLower(path.Base(name))
	ext := path.Ext(base)
	switch {
	case strings.HasPrefix(name, "files/tmp/"):
		return "it is in files/tmp/"
	case base == ".env" || strings.HasPrefix(base, ".env.") || ext == ".key" || ext == ".pem" || strings.HasPrefix(base, "id_"):
		return "its name looks like a secret's"
	case size > MaxText:
		return "it is larger than 1 MB"
	case !utf8.Valid(content):
		return "it is not text"
	case (ext == ".json" || ext == ".csv" || ext == ".log" || ext == ".jsonl") && size > maxData:
		return "it is data, of more than 20 KB"
	}
	return ""
}

// Title is a file's title: the one in its frontmatter, or its first
// heading, or "".
func Title(content string) string {
	lines := strings.Split(content, "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for _, line := range lines[1:] {
			if strings.TrimSpace(line) == "---" {
				break
			}
			if name, value, ok := strings.Cut(line, ":"); ok && (strings.TrimSpace(name) == "title" || strings.TrimSpace(name) == "name") {
				return strings.Trim(strings.TrimSpace(value), `"'`)
			}
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(line[2:])
		}
	}
	return ""
}

// Split cuts a text file in passages, at its headings and its blank lines,
// never inside a block of code. Each passage knows the headings above it.
func Split(name, content, about string) []Chunk {
	title := Title(content)
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var chunks []Chunk
	var trail []string // the headings above, by level
	var body []string
	first, size, fenced := 1, 0, false
	header := func() string {
		where := name
		parts := trail
		if title != "" && (len(parts) == 0 || parts[0] != title) {
			parts = append([]string{title}, parts...)
		}
		if len(parts) > 0 {
			where += " · " + strings.Join(parts, " › ")
		}
		if about != "" {
			where += "\n" + about
		}
		return where
	}
	head := header()
	flush := func(last int) {
		text := strings.TrimSpace(strings.Join(body, "\n"))
		if text != "" {
			if n := len(chunks); n > 0 && len(text) < least && len(chunks[n-1].Body)+len(text) < most && chunks[n-1].Header == head {
				chunks[n-1].Body += "\n\n" + text // too small to stand alone
				chunks[n-1].Last = last
			} else if len(chunks) < MaxChunks {
				chunks = append(chunks, Chunk{Seq: len(chunks), First: first, Last: last, Header: head, Body: text})
			}
		}
		body, size, first = nil, 0, last+1
	}
	for i, line := range lines {
		n := i + 1
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
		}
		level := 0
		if !fenced {
			for level < len(line) && level < 6 && line[level] == '#' {
				level++
			}
			if level > 0 && (level >= len(line) || line[level] != ' ') {
				level = 0
			}
		}
		switch {
		case level > 0:
			// A heading starts a passage, under its own trail; what came
			// before, if it is too small to stand alone, goes with it.
			if size >= least {
				flush(n - 1)
			}
			if level-1 < len(trail) {
				trail = trail[:level-1]
			}
			for len(trail) < level-1 {
				trail = append(trail, "")
			}
			trail = append(trail, strings.TrimSpace(line[level:]))
			head = header()
		case !fenced && trimmed == "" && size >= target:
			flush(n)
			continue
		case size+len(line) > most && len(body) > 0:
			flush(n - 1) // even inside a block of code: a passage has a most
		}
		body = append(body, line)
		size += len(line) + 1
	}
	flush(len(lines))
	return chunks
}
