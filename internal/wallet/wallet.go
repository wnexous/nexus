// Package wallet is how the keys kept in wallets are used: by a sentinel,
// which is given some, and by a command of an agent that is in the wallet. A
// key is named wallet/KEY, and reaches the script or the command as KEY. Its
// value is hidden in whatever comes back.
package wallet

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"nexus/internal/db"
)

// Mistake is what is wrong with the keys someone named.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// variable is a key that can be an environment variable.
var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidKey tells whether a new key may have this name: that of an
// environment variable, which is what a command gets it as.
func ValidKey(key string) bool { return len(key) <= 100 && variable.MatchString(key) }

// Check refuses names that aren't wallet/KEY, and two keys that would reach
// the script or the command by the same name.
func Check(names []string) error {
	from := map[string]string{}
	for _, name := range names {
		wallet, key, ok := strings.Cut(name, "/")
		if !ok || wallet == "" || key == "" {
			return Mistake(fmt.Sprintf("a key is named by its wallet, like wallet/KEY, not %q", name))
		}
		if other, taken := from[key]; taken && other != wallet {
			return Mistake(fmt.Sprintf("%s/%s and %s would come by the same name, %s: choose one", other, key, name, key))
		}
		from[key] = wallet
	}
	return nil
}

// Values returns the values of the keys named, by KEY, for a sentinel or to
// hide them; those that don't exist are left out.
func Values(ctx context.Context, q *db.Queries, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := q.SecretValues(ctx, names)
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, err
}

// ForAgent returns the values of the keys an agent named for a command. One
// that doesn't exist, or whose wallet the agent isn't in, is a Mistake: the
// two aren't told apart.
func ForAgent(ctx context.Context, q *db.Queries, agent string, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	if err := Check(names); err != nil {
		return nil, err
	}
	rows, err := q.AgentSecretValues(ctx, db.AgentSecretValuesParams{Agent: agent, Names: names})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	for _, name := range names {
		_, key, _ := strings.Cut(name, "/")
		if _, ok := out[key]; !ok {
			return nil, Mistake(fmt.Sprintf("there is no key %q that you may use: wallet_list tells which you may", name))
		}
		if !variable.MatchString(key) {
			return nil, Mistake(fmt.Sprintf("%q can't be the name of an environment variable: a person has to save it again by another name", key))
		}
	}
	return out, nil
}

// minHidden is the shortest value that is hidden: a shorter one would be
// found in ordinary text.
const minHidden = 6

// Hide puts [secret KEY] in place of the values in a text.
func Hide(text string, values map[string]string) string {
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if len(value) >= minHidden {
			keys = append(keys, key)
		}
	}
	// The longest first, in case one value is part of another.
	sort.Slice(keys, func(i, j int) bool {
		a, b := values[keys[i]], values[keys[j]]
		return len(a) > len(b) || len(a) == len(b) && keys[i] < keys[j]
	})
	for _, key := range keys {
		text = strings.ReplaceAll(text, values[key], "[secret "+key+"]")
	}
	return text
}
