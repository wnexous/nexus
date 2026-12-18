package agent

import (
	"context"
	"log"

	"nexus/internal/db"
)

// Words is a sentence Nexus writes for people, in each language a profile
// can have. Nexus writes it in the language of the first person's profile.
type Words struct{ EN, PT string }

// In is the sentence in a language: Portuguese for pt-BR, English for any other.
func (w Words) In(lang string) string {
	if lang == "pt-BR" {
		return w.PT
	}
	return w.EN
}

// Language is the one Nexus writes in: the first person's, or English if it
// can't be read. A sentence is often written as something ends, so it is read
// even then.
func Language(ctx context.Context, q *db.Queries) string {
	lang, err := q.NexusLanguage(context.WithoutCancel(ctx))
	if err != nil {
		log.Printf("nexus's language: %v", err)
		return "en"
	}
	return lang
}
