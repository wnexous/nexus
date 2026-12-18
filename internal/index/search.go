package index

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"nexus/internal/db"
	"nexus/internal/embed"
)

// Query is what to find.
type Query struct {
	Text   string
	Also   []string   // other ways to say it
	Folder string     // only files whose path starts with it
	Author string     // only files last written by it
	Since  *time.Time // only files changed on or after it
	Limit  int        // how many passages: 5 if 0, 10 at most
}

// Result is a passage found.
type Result struct {
	Path     string  `json:"path"`
	Lines    string  `json:"lines"`
	Match    string  `json:"match"` // strong, fair or weak
	Score    float32 `json:"score"`
	Title    string  `json:"title,omitempty"`
	Author   string  `json:"author,omitempty"`
	Modified string  `json:"modified,omitempty"`
	Changed  bool    `json:"changed_since_indexed,omitempty"`
	Text     string  `json:"text"`
}

// Found is what a search answers.
type Found struct {
	Results []Result `json:"results"`
	// Index says how the passages were found: "by meaning and words", or
	// "by words only" with why.
	Index string `json:"index"`
}

// The bands of a cosine, for EmbeddingGemma as llama.cpp serves it: on notes
// in Portuguese a right passage scored 0.26 to 0.44, and the best wrong one
// 0.19 to 0.25. So a passage that leads the next file's by lead is fair
// too, if it is over floor: alone at the top is worth more than its score.
const (
	strong, fair = 0.45, 0.33
	lead, floor  = 0.03, 0.25
)

const perFile = 2 // passages of one file in a result

type scored struct {
	path  string
	seq   int32
	score float32
	gate  bool // it has every word of the query
}

// Search finds the passages that best answer a query: by meaning, if there
// is a model, with those that have all of its words first when they are few
// enough to mean something; or else by words only.
func (x *Index) Search(ctx context.Context, query Query) (Found, error) {
	query.Text = strings.TrimSpace(query.Text)
	if query.Text == "" {
		return Found{}, fmt.Errorf("the query is empty")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 5
	}
	limit = min(limit, 10)
	q := db.New(x.Pool)
	found := Found{Results: []Result{}, Index: "by meaning and words"}
	var ranked []scored

	var vectors []db.VectorsRow
	var asked [][]float32
	if x.Embed != nil {
		var err error
		if asked, err = x.Embed.Embed(ctx, append([]string{query.Text}, query.Also...), true); err != nil {
			found.Index = "by words only: the model that reads meaning is out (" + err.Error() + ")"
		} else if vectors, err = q.Vectors(ctx, db.VectorsParams{Model: x.Embed.Model(), Folder: query.Folder, Author: query.Author, Since: query.Since}); err != nil {
			return found, err
		}
	} else {
		found.Index = "by words only: no model that reads meaning is set up"
	}

	if len(vectors) > 0 {
		for _, v := range vectors {
			vec := unpack(v.Vec)
			var best float32 = -1
			for _, a := range asked {
				best = max(best, embed.Dot(a, vec))
			}
			ranked = append(ranked, scored{path: v.Path, seq: v.Seq, score: best})
		}
		// The gate: passages with every word go first, if they are of few files.
		all, err := q.ChunksByAllWords(ctx, db.ChunksByAllWordsParams{Query: query.Text, Folder: query.Folder, Author: query.Author, Since: query.Since})
		if err != nil {
			return found, err
		}
		gated, filesOf := map[string]bool{}, map[string]bool{}
		for _, c := range all {
			gated[fmt.Sprintf("%s\x00%d", c.Path, c.Seq)] = true
			filesOf[c.Path] = true
		}
		if n := len(filesOf); n >= 1 && n <= 3 {
			for i := range ranked {
				ranked[i].gate = gated[fmt.Sprintf("%s\x00%d", ranked[i].path, ranked[i].seq)]
			}
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].gate != ranked[j].gate {
				return ranked[i].gate
			}
			return ranked[i].score > ranked[j].score
		})
	} else {
		if x.Embed != nil && found.Index == "by meaning and words" {
			found.Index = "by words only: no passage has a vector yet"
		}
		words, err := q.ChunksByAnyWord(ctx, db.ChunksByAnyWordParams{Query: query.Text, Folder: query.Folder, Author: query.Author, Since: query.Since, MaxChunks: 50})
		if err != nil {
			return found, err
		}
		for _, w := range words {
			ranked = append(ranked, scored{path: w.Path, seq: w.Seq, score: w.Rank, gate: true})
		}
	}

	// How far the first passage is ahead of the best of another file.
	var ahead float32
	for _, r := range ranked {
		if len(vectors) > 0 && r.path != ranked[0].path {
			ahead = ranked[0].score - r.score
			break
		}
	}
	count, good := map[string]int{}, 0
	for i, r := range ranked {
		if len(found.Results) == limit {
			break
		}
		if count[r.path] == perFile {
			continue
		}
		c, err := q.GetChunk(ctx, db.GetChunkParams{Path: r.path, Seq: r.seq})
		if err != nil {
			continue // the file changed meanwhile
		}
		count[r.path]++
		result := Result{
			Path: c.Path, Lines: fmt.Sprintf("%d-%d", c.FirstLine, c.LastLine), Score: r.score, Title: c.Title,
			Author: c.Author, Changed: c.Stale, Text: c.Body,
		}
		if c.Modified != nil {
			result.Modified = c.Modified.Format("2006-01-02")
		}
		switch {
		case len(vectors) == 0:
			result.Match = "has the words"
		case r.gate, r.score >= strong:
			result.Match = "strong" // every word of the question, or its meaning
		case r.score >= fair, i == 0 && r.score >= floor && ahead >= lead:
			result.Match = "fair"
		default:
			result.Match = "weak"
		}
		// Weak ones only come when there is nothing better, and few of them.
		if result.Match == "weak" && (good > 0 || len(found.Results) == 3) {
			break
		}
		if result.Match != "weak" {
			good++
		}
		found.Results = append(found.Results, result)
	}
	return found, nil
}

// Status says how the index is, in a sentence, for people.
type Status struct {
	Files      int64  `json:"files"`       // with passages
	Skipped    int64  `json:"skipped"`     // left out, each with its reason
	Waiting    int64  `json:"waiting"`     // changed, and not indexed yet
	Chunks     int64  `json:"chunks"`      // passages
	WithVector int64  `json:"with_vector"` // passages found by meaning
	Model      string `json:"model"`       // that reads meaning; "" if none
}

func (x *Index) Status(ctx context.Context) (Status, error) {
	model := ""
	if x.Embed != nil {
		model = x.Embed.Model()
	}
	s, err := db.New(x.Pool).IndexStatus(ctx, model)
	return Status{Files: s.Files, Skipped: s.Skipped, Waiting: s.Waiting, Chunks: s.Chunks, WithVector: s.WithVector, Model: model}, err
}
