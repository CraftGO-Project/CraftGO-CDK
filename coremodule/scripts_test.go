package coremodule

import (
	"encoding/json"
	"testing"
)

func scriptModule() *Module {
	m := &Module{Name: "permcore", scriptHandlers: map[string]ScriptHandler{}}
	m.scriptHandlers["has"] = func(c *ScriptCall) (any, error) {
		p, err := c.Player(0, "player")
		if err != nil {
			return nil, err
		}
		node, err := c.String(1, "node")
		if err != nil {
			return nil, err
		}
		return p == "u1" && node == "a.b", nil
	}
	m.scriptHandlers["boom"] = func(c *ScriptCall) (any, error) { panic("x") }
	return m
}

func reply(t *testing.T, m *Module, req string) map[string]any {
	t.Helper()
	out := m.serveScript([]byte(req))
	if out == nil {
		return nil
	}
	var r map[string]any
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestServeScript(t *testing.T) {
	m := scriptModule()
	cases := []struct {
		req    string
		ok     bool
		result any
		code   string
	}{
		{`{"id":"1","method":"has","args":[{"uuid":"u1","name":"Steve"},"a.b"]}`, true, true, ""},
		{`{"id":"2","method":"has","args":["u1"],"kwargs":{"node":"a.c"}}`, true, false, ""},
		{`{"id":"3","method":"has","kwargs":{"player":"u1","node":"a.b"}}`, true, true, ""},
		{`{"id":"4","method":"has","args":["u1"]}`, false, nil, "bad_args"},
		{`{"id":"5","method":"nope"}`, false, nil, "no_method"},
		{`{"id":"6","method":"boom"}`, false, nil, "error"},
	}
	for _, c := range cases {
		r := reply(t, m, c.req)
		if r["ok"] != c.ok {
			t.Fatalf("%s: %v", c.req, r)
		}
		if c.ok && r["result"] != c.result {
			t.Fatalf("%s: result %v", c.req, r["result"])
		}
		if !c.ok && r["code"] != c.code {
			t.Fatalf("%s: code %v", c.req, r["code"])
		}
	}
	if r := reply(t, m, `{"method":"has"}`); r != nil {
		t.Fatal("no id must give no reply")
	}
	r := reply(t, m, `{"id":"7","method":"_methods"}`)
	if l, _ := r["result"].([]any); len(l) != 2 || l[0] != "boom" {
		t.Fatalf("_methods: %v", r)
	}
	if err := m.HandleScript("Bad Name", nil); err == nil {
		t.Fatal("bad name accepted")
	}
}
