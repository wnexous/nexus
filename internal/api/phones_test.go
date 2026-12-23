package api

import (
	"strings"
	"testing"

	"nexus/internal/connection/ssh/sshtest"
	"nexus/internal/phone"
)

type phoneList struct {
	Phones []struct {
		Slug        string
		Environment string
		Port        int
		Width       int
		Height      int
		Agents      []string
		AllAgents   bool `json:"all_agents"`
		Enabled     bool
		State       phone.State
	}
	Image string
}

// Phones are kept on an environment, each with a port of its own there;
// nothing starts until someone acts.
func TestPhones(t *testing.T) {
	server := sshtest.New(t, "pw")
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/environments", object{"slug": "box", "kind": "ssh", "name": "Box",
		"config": object{"host": server.Host, "port": server.Port, "user": "ana", "auth": "key"}}, 204, nil)
	var environments []struct {
		Info struct {
			PublicKey string `json:"public_key"`
		}
	}
	c.do("GET", "/api/environments", nil, 200, &environments)
	server.Allow(t, environments[0].Info.PublicKey)

	c.do("POST", "/api/phones", object{"slug": "zap", "name": "Zap", "environment": "nada"}, 400, nil)
	c.do("POST", "/api/phones", object{"slug": "Zap", "name": "Zap", "environment": "box"}, 400, nil)
	c.do("POST", "/api/phones", object{"slug": "zap", "name": "Zap", "environment": "box", "width": 100}, 400, nil)
	c.do("POST", "/api/phones", object{"slug": "zap", "name": "Zap", "description": "o WhatsApp da loja", "environment": "box", "agents": []string{"ana"}}, 204, nil)
	c.do("POST", "/api/phones", object{"slug": "zap", "name": "Outro", "environment": "box"}, 409, nil)
	c.do("POST", "/api/phones", object{"slug": "banco", "name": "Banco", "environment": "box", "width": 1080, "height": 1920}, 204, nil)
	c.do("POST", "/api/phones", object{"slug": "x", "name": "X", "environment": "box", "agents": []string{"ninguem"}}, 400, nil)

	var list phoneList
	c.do("GET", "/api/phones", nil, 200, &list)
	if len(list.Phones) != 2 || list.Image == "" {
		t.Fatalf("list: %+v", list)
	}
	banco, zap := list.Phones[0], list.Phones[1]
	if zap.Port != 15600 || banco.Port != 15601 || zap.Width != 720 || zap.Height != 1440 || banco.Width != 1080 ||
		!zap.Enabled || len(zap.Agents) != 1 || zap.State.Running || zap.Environment != "box" {
		t.Fatalf("list: %+v", list)
	}

	c.do("PUT", "/api/phones/zap", object{"name": "Zap", "agents": []string{}, "all_agents": true, "enabled": true}, 204, nil)
	c.do("PUT", "/api/phones/nada", object{"name": "x", "enabled": true}, 404, nil)
	c.do("GET", "/api/phones", nil, 200, &list)
	if !list.Phones[1].AllAgents || len(list.Phones[1].Agents) != 0 {
		t.Fatalf("after the change: %+v", list.Phones[1])
	}
	// Stopped, it has no picture; off, nothing is done in it.
	c.do("GET", "/api/phones/zap/screenshot", nil, 409, nil)
	c.do("PUT", "/api/phones/banco", object{"name": "Banco", "enabled": false}, 204, nil)
	c.do("POST", "/api/phones/banco/act", object{"action": "read"}, 409, nil)
	c.do("POST", "/api/phones/banco/start", nil, 409, nil)
	c.do("POST", "/api/phones/zap/act", object{"action": "dance"}, 400, nil)
	var me struct{ Handle string }
	c.do("GET", "/api/me", nil, 200, &me)
	// The test server runs nothing and says so: the phone starts, as far as
	// Nexus can tell, and its screen can't be read.
	var answer struct{ Text string }
	c.do("POST", "/api/phones/zap/act", object{"action": "read"}, 200, &answer)
	if !strings.Contains(answer.Text, "phone zap, 720x1440") || !strings.Contains(answer.Text, "couldn't be read") {
		t.Errorf("read: %q", answer.Text)
	}
	c.do("POST", "/api/phones/zap/act", object{"action": "tap", "ref": 3}, 409, nil) // no such element
	c.do("POST", "/api/phones/zap/act", object{"action": "type", "text": "olá"}, 409, nil)
	c.do("GET", "/api/phones", nil, 200, &list)
	if s := list.Phones[1].State; !s.Running || s.Driver != "user:"+me.Handle {
		t.Errorf("after acting: %+v", s)
	}
	// The person gives it back, and takes it again.
	c.do("POST", "/api/phones/zap/give", nil, 200, nil)
	c.do("GET", "/api/phones", nil, 200, &list)
	if s := list.Phones[1].State; !s.Running || s.Driver != "" {
		t.Errorf("given back: %+v", s)
	}
	var state phone.State
	c.do("POST", "/api/phones/zap/take", nil, 200, &state)
	if state.Driver != "user:"+me.Handle {
		t.Errorf("taken: %+v", state)
	}
	// A person's look at the screen, as the page's previews, takes nothing.
	c.do("PUT", "/api/phones/zap", object{"name": "Zap", "all_agents": true, "enabled": true}, 204, nil)
	c.do("POST", "/api/phones/zap/stop", nil, 204, nil)
	c.do("POST", "/api/phones/zap/start", nil, 200, nil)
	c.do("GET", "/api/phones/zap/screenshot", nil, 200, nil)
	c.do("GET", "/api/phones", nil, 200, &list)
	if s := list.Phones[1].State; !s.Running || s.Driver != "" {
		t.Errorf("after a look: %+v", s)
	}
	c.do("POST", "/api/phones/zap/stop", nil, 204, nil)
	c.do("POST", "/api/phones/zap/give", nil, 409, nil)
	c.do("GET", "/api/phones", nil, 200, &list)
	if list.Phones[1].State.Running {
		t.Errorf("after stopping: %+v", list.Phones[1].State)
	}
	// The environment can't go while it has phones.
	c.do("DELETE", "/api/environments/box", nil, 409, nil)
}

func TestPhonePort(t *testing.T) {
	if p := phone.Port(nil); p != 15600 {
		t.Errorf("first: %d", p)
	}
	if p := phone.Port([]int32{15600, 15602}); p != 15601 {
		t.Errorf("a gap: %d", p)
	}
}
