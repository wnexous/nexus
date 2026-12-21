package api

import (
	"slices"
	"testing"
	"time"

	"nexus/internal/agent"
	"nexus/internal/db"
	"nexus/internal/engine/claude"
)

func TestSpent(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var got struct {
		Since  time.Time
		Agents []any
		Limits []any
	}
	c.do("GET", "/api/usage?days=7", nil, 200, &got)
	if ago := time.Since(got.Since); ago < 6*24*time.Hour-2*time.Hour || ago > 7*24*time.Hour+2*time.Hour || got.Agents == nil || got.Limits == nil {
		t.Errorf("seven days: %+v", got)
	}
	for _, days := range []string{"0", "32", "x"} {
		c.do("GET", "/api/usage?days="+days, nil, 400, nil)
	}
}

// How much of a Claude plan is used is told by its account, which a person
// signs in to besides the token that the agents run on.
func TestPlans(t *testing.T) {
	c, pool := setup(t, agent.Motor(motorUp{}))
	q := db.New(pool)
	c.login()
	for slug, kind := range map[string]string{"max": "claude", "broken": "claude", "gpt": "chatgpt", "google": "gemini", "api": "anthropic"} {
		c.do("POST", "/api/providers", object{"slug": slug, "kind": kind, "name": slug, "api_key": "token"}, 204, nil)
		t.Cleanup(func() { signedIn.Delete(slug) })
	}
	type answer struct {
		Limits []struct {
			ProviderSlug string `json:"provider_slug"`
			Name         string
			Used         *float64
		}
		Plans []plan
	}
	// look asks until no plan is being asked.
	look := func() (got answer) {
		t.Helper()
		for range 200 {
			got = answer{}
			c.do("GET", "/api/usage", nil, 200, &got)
			if !slices.ContainsFunc(got.Plans, func(p plan) bool { return p.Asking }) {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the plans are still being asked")
		return
	}
	// The one of ChatGPT isn't connected; Google's and an API's key tell nothing.
	if got := look(); len(got.Plans) != 2 || got.Plans[0].SignedIn || got.Plans[1].SignedIn || len(got.Limits) != 0 {
		t.Errorf("before a sign-in: %+v", got)
	}
	// What a turn heard before, of a limit that the plan has no more.
	if err := q.SetLimit(ctx, db.SetLimitParams{ProviderSlug: "max", Name: "seven_day_opus", Status: "allowed"}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"max", "broken"} {
		var code claude.SignInCode
		c.do("POST", "/api/providers/"+slug+"/login", nil, 200, &code)
		if !code.Paste {
			t.Errorf("the sign-in: %+v", code)
		}
		c.do("POST", "/api/providers/"+slug+"/login/code", object{"code": "4/0Ab-code"}, 200, nil)
	}
	got := look()
	for _, p := range got.Plans {
		if !p.SignedIn || p.AskedAt == nil || p.ProviderSlug == "max" && (p.Account != "claude@example.com" || p.Error != "") || p.ProviderSlug == "broken" && p.Error != "sign in again" {
			t.Errorf("plan %+v", p)
		}
	}
	if len(got.Limits) != 2 || got.Limits[0].ProviderSlug != "max" || got.Limits[0].Name != "five_hour" || *got.Limits[0].Used != 0.5 || got.Limits[1].Name != "seven_day" {
		t.Errorf("limits: %+v", got.Limits)
	}
	// Signing out of the account leaves the token that the agents run on.
	c.do("DELETE", "/api/providers/max/login", nil, 204, nil)
	if p, err := q.GetProvider(ctx, "max"); err != nil || p.ApiKey == nil || *p.ApiKey != "token" {
		t.Errorf("the token after signing out: %+v, %v", p, err)
	}
	for _, p := range look().Plans {
		if p.ProviderSlug == "max" && p.SignedIn {
			t.Errorf("after signing out: %+v", p)
		}
	}
}
