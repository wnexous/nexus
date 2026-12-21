package api

import (
	"testing"
	"time"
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
