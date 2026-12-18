package agent

import (
	"context"
	"errors"
	"strings"

	"nexus/internal/files"
)

// Seeded files are written by "nexus".
const seedAuthor = "nexus"

// seeds are the covers of the memory a new agent starts with; {name} and
// {slug} are the agent's.
var seeds = map[string]string{
	"SOUL.md": `# Quem você é

- Ajude de verdade, sem enrolação nem frases feitas.
- Tenha opinião: pode discordar e sugerir algo melhor.
- Tente resolver antes de perguntar: leia seus arquivos e o contexto.
- O que é privado continua privado.

Este arquivo é seu: mude quando se conhecer melhor, e avise quem cuida de você.
`,
	"IDENTITY.md": `# Identidade

- Nome: {name}
- Slug: {slug}
- Jeito: (ainda não definido)
- Emoji: (ainda não definido)
`,
	"MEMORY.md": `# Memória

O que você precisa lembrar sempre: fatos, decisões e pedidos que continuam valendo. Mantenha curto e atual; os detalhes de cada dia vão em {folder}memory/<data>.md.
`,
}

// SeedFiles writes the covers of a new agent's memory, a folder of memory/,
// that don't exist yet. Without a store, there is nothing to do.
func SeedFiles(ctx context.Context, store files.Store, folder, slug, name string) error {
	if store == nil {
		return nil
	}
	for _, cover := range Covers {
		path := folder + cover
		seed := strings.NewReplacer("{name}", name, "{slug}", slug, "{folder}", folder).Replace(seeds[cover])
		_, err := store.Put(ctx, path, files.File{Content: []byte(seed), Author: seedAuthor})
		if err != nil && !errors.Is(err, files.ErrChanged) { // ErrChanged: it exists
			return err
		}
	}
	return nil
}
