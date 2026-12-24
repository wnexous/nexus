package api

import (
	"maps"
	"testing"
)

// TestLeftOut is what a change says nothing of: it stays as it is. A cron
// changed by an agent that didn't send enabled was off from then on, and
// nothing told.
func TestLeftOut(t *testing.T) {
	c, _ := setup(t)
	c.login()
	for _, tt := range []struct {
		list string // its route, and the field of the list that has them, if it isn't the whole answer
		in   string
		body object
		post int
		keep []string // what stays as it is when left out, all of it on
	}{
		{"/api/agents", "", agentBody(object{}), 200, []string{"enabled"}},
		{"/api/crons", "", object{"name": "Daily", "description": "Sum up.", "expression": "0 10 24 12 *", "event_type": "day.end"}, 204, []string{"enabled"}},
		{"/api/sentinels", "", object{"name": "Site", "description": "", "code": "export default () => 1", "fires": "change", "secrets": []string{}, "event_types": []string{"tick"}}, 204, []string{"enabled"}},
		{"/api/webhooks", "", object{"name": "Out", "url": "https://example.com/in", "event_types": []string{"tick"}}, 204, []string{"enabled"}},
		{"/api/browsers", "browsers", object{"name": "Web", "agents": []string{}}, 204, []string{"enabled", "keep_open", "notifications"}},
	} {
		body := func(more object) object {
			b := maps.Clone(tt.body)
			maps.Copy(b, more)
			return b
		}
		saved := func() object {
			t.Helper()
			var all []object
			if tt.in == "" {
				c.do("GET", tt.list, nil, 200, &all)
			} else {
				var answer map[string]any
				c.do("GET", tt.list, nil, 200, &answer)
				for _, one := range answer[tt.in].([]any) {
					all = append(all, one.(map[string]any))
				}
			}
			for _, one := range all {
				if one["slug"] == "x" {
					return one
				}
			}
			t.Fatalf("%s: it isn't there", tt.list)
			return nil
		}
		c.do("POST", tt.list, body(object{"slug": "x"}), tt.post, nil)
		put := func(more object) { t.Helper(); c.do("PUT", tt.list+"/x", body(more), tt.post, nil) }
		for _, is := range []bool{true, false} {
			all := object{}
			for _, k := range tt.keep {
				all[k] = is
			}
			put(all)
			put(object{})
			for _, k := range tt.keep {
				if now := saved()[k]; now != is {
					t.Errorf("%s: %s was %v, and a change without it made it %v", tt.list, k, is, now)
				}
			}
		}
	}
}
