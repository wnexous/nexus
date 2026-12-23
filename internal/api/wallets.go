package api

import (
	"net/http"
	"slices"
	"time"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/wallet"
)

// Wallets keep the keys of other services, and say which agents may use
// them. A value goes in and never comes out.

type walletInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Agents      []string `json:"agents"` // that may use its keys
}

type secretOutput struct {
	Key       string     `json:"key"`
	UpdatedAt time.Time  `json:"updated_at"` // when its value last changed
	UsedAt    *time.Time `json:"used_at"`
	UsedBy    string     `json:"used_by"` // agent:<slug> or sentinel:<slug>
}

func (s *Server) listWallets(_ http.ResponseWriter, r *http.Request) (any, error) {
	wallets, err := s.q.ListWallets(r.Context())
	if err != nil {
		return nil, err
	}
	keys, err := s.q.ListSecrets(r.Context())
	if err != nil {
		return nil, err
	}
	type output struct {
		db.ListWalletsRow
		Secrets []secretOutput `json:"secrets"`
	}
	out := make([]output, len(wallets))
	for i, w := range wallets {
		out[i] = output{w, []secretOutput{}}
		for _, k := range keys {
			if k.WalletSlug == w.Slug {
				out[i].Secrets = append(out[i].Secrets, secretOutput{k.Key, k.UpdatedAt, k.UsedAt, k.UsedBy})
			}
		}
	}
	return out, nil
}

func (s *Server) createWallet(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		walletInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := s.letIn(w, r, in.Slug, in.Agents, in); err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.CreateWallet(r.Context(), db.CreateWalletParams{Slug: in.Slug, Name: in.Name, Description: in.Description}); err != nil {
			return err
		}
		return q.AddWalletAgents(r.Context(), db.AddWalletAgentsParams{Slug: in.Slug, Agents: in.Agents})
	})
}

func (s *Server) updateWallet(w http.ResponseWriter, r *http.Request) (any, error) {
	var in walletInput
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	was, err := s.q.WalletAgents(r.Context(), slug)
	if err != nil {
		return nil, err
	}
	added := slices.DeleteFunc(slices.Clone(in.Agents), func(a string) bool { return slices.Contains(was, a) })
	if err := s.letIn(w, r, slug, added, in); err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		if err := found(q.UpdateWallet(r.Context(), db.UpdateWalletParams{Slug: slug, Name: in.Name, Description: in.Description})); err != nil {
			return err
		}
		if err := q.RemoveOtherWalletAgents(r.Context(), db.RemoveOtherWalletAgentsParams{Slug: slug, Agents: in.Agents}); err != nil {
			return err
		}
		return q.AddWalletAgents(r.Context(), db.AddWalletAgentsParams{Slug: slug, Agents: in.Agents})
	})
}

// letIn makes an agent that puts agents in a wallet, itself or others, wait
// for a person: who is in it may use its keys for anything.
func (s *Server) letIn(w http.ResponseWriter, r *http.Request, slug string, added []string, in any) error {
	if len(added) == 0 || caller.Agent(r.Context()) == "" {
		return nil
	}
	return s.asks(w, r, agent.Words{
		EN: "put " + named(added...) + " in the wallet " + named(slug) + ", to use its keys",
		PT: "pôr " + named(added...) + " na carteira " + named(slug) + ", para usar as chaves dela",
	}, in)
}

func (s *Server) deleteWallet(w http.ResponseWriter, r *http.Request) (any, error) {
	slug := r.PathValue("slug")
	if caller.Agent(r.Context()) != "" {
		keys, err := s.q.ListSecrets(r.Context())
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(keys, func(k db.ListSecretsRow) bool { return k.WalletSlug == slug }) {
			if err := s.asks(w, r, agent.Words{
				EN: "delete the wallet " + named(slug) + ", with its keys",
				PT: "apagar a carteira " + named(slug) + ", com as chaves dela",
			}, nil); err != nil {
				return nil, err
			}
		}
	}
	return nil, found(s.q.DeleteWallet(r.Context(), slug))
}

func (s *Server) saveSecret(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Value string `json:"value"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug, key := r.PathValue("slug"), r.PathValue("key")
	if in.Value == "" {
		return nil, fail(http.StatusBadRequest, "value is required")
	}
	if !wallet.ValidKey(key) {
		// One saved before wallets keeps its name while it is there.
		names, err := s.q.SecretValues(r.Context(), []string{slug + "/" + key})
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			return nil, fail(http.StatusBadRequest, "a key is named like an environment variable: letters, digits and _, not starting with a digit")
		}
	}
	return nil, s.q.SaveSecret(r.Context(), db.SaveSecretParams{Wallet: slug, Key: key, Value: in.Value})
}

func (s *Server) deleteSecret(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteSecret(r.Context(), db.DeleteSecretParams{Wallet: r.PathValue("slug"), Key: r.PathValue("key")}))
}
