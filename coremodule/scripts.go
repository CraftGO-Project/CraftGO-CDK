package coremodule

// Methods RESR scripts can call by module name (CraftGO-Docs D93). A web panel script (Python or JS,
// RESR SDK) writes
//
//	perm = s.module("permcore")
//	if perm.has(e.player, "craftgo.cmi.fly"): ...
//
// and the module answers with HandleScript:
//
//	m.HandleScript("has", func(c *coremodule.ScriptCall) (any, error) {
//		player, _ := c.Player(0, "player")
//		node, _ := c.String(1, "node")
//		return check(player, node), nil
//	})
//
// No new CoreServer is needed: scripts and modules meet on the game servers' Redis, which both already use.
//
//	script -> module   craftgo:<module>:*script*:call    {"id","method","args":[…],"kwargs":{…},"script","server"}
//	module -> scripts  craftgo:<module>:*script*:reply   {"id","ok":true,"result":…} or {"id","ok":false,"error","code"}
//
// Only methods opened with HandleScript answer; any other name gets code "no_method". The built-in method
// "_methods" lists them. A player argument may be a UUID string, a name the script resolved itself, or the
// SDK's player object ({"uuid","name"}); use ScriptCall.Player to read any of these.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ScriptCall is one call from a script.
type ScriptCall struct {
	Method string
	Args   []json.RawMessage
	Kwargs map[string]json.RawMessage
	Script string // the script's name, when the SDK knows it
	Server string // the RESR server id the script runs against ("*" for web panel scripts)
	At     time.Time
}

// ScriptHandler answers a script call. The result is sent as JSON (numbers, strings, bools, nil, slices,
// maps, structs). Return ScriptError to choose the code the script sees.
type ScriptHandler func(c *ScriptCall) (any, error)

// ScriptError is an error with a code a script can test (QueryError.code in Python, err.code in JS).
type ScriptError struct{ Code, Message string }

func (e *ScriptError) Error() string { return e.Code + ": " + e.Message }

// ScriptErrorf makes a ScriptError.
func ScriptErrorf(code, format string, args ...any) error {
	return &ScriptError{Code: code, Message: fmt.Sprintf(format, args...)}
}

var scriptMethodName = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

// ScriptCallChannel and ScriptReplyChannel are the Redis channels of module name's script methods.
func ScriptCallChannel(name string) string  { return "craftgo:" + name + ":*script*:call" }
func ScriptReplyChannel(name string) string { return "craftgo:" + name + ":*script*:reply" }

// HandleScript opens method to RESR scripts (before Run). Calls run on their own goroutines, at most
// 64 at a time, so guard shared state with a mutex. Method names are [a-z][a-z0-9_.]{0,63}.
func (m *Module) HandleScript(method string, h ScriptHandler) error {
	if !scriptMethodName.MatchString(method) {
		return fmt.Errorf("script method name %q: use [a-z][a-z0-9_.]{0,63}", method)
	}
	m.mu.Lock()
	first := m.scriptHandlers == nil
	if first {
		m.scriptHandlers = map[string]ScriptHandler{}
		m.scriptSlots = make(chan struct{}, 64)
	}
	m.scriptHandlers[method] = h
	m.mu.Unlock()
	if !first {
		return nil
	}
	return m.Subscribe(ScriptCallChannel(m.Name), func(payload []byte) {
		select {
		case m.scriptSlots <- struct{}{}:
		default:
			m.replyBusy(payload) // too busy: answer at once instead of queueing behind Run
			return
		}
		go func() {
			defer func() { <-m.scriptSlots }()
			if out := m.serveScript(payload); out != nil {
				_ = m.Publish(ScriptReplyChannel(m.Name), out)
			}
		}()
	})
}

func (m *Module) replyBusy(payload []byte) {
	var req struct{ ID string }
	if json.Unmarshal(payload, &req) != nil || req.ID == "" {
		return
	}
	out, _ := json.Marshal(map[string]any{"id": req.ID, "ok": false, "code": "busy", "error": m.Name + " is busy, try again"})
	go m.Publish(ScriptReplyChannel(m.Name), out)
}

// serveScript answers one request (nil when it is not one: no id).
func (m *Module) serveScript(payload []byte) []byte {
	var req struct {
		ID     string                     `json:"id"`
		Method string                     `json:"method"`
		Args   []json.RawMessage          `json:"args"`
		Kwargs map[string]json.RawMessage `json:"kwargs"`
		Script string                     `json:"script"`
		Server string                     `json:"server"`
	}
	if len(payload) > 1<<20 || json.Unmarshal(payload, &req) != nil || req.ID == "" || len(req.ID) > 64 {
		return nil
	}
	fail := func(code, msg string) []byte {
		b, _ := json.Marshal(map[string]any{"id": req.ID, "ok": false, "code": code, "error": msg})
		return b
	}
	m.mu.Lock()
	h := m.scriptHandlers[req.Method]
	names := make([]string, 0, len(m.scriptHandlers))
	for n := range m.scriptHandlers {
		names = append(names, n)
	}
	m.mu.Unlock()
	if req.Method == "_methods" {
		sort.Strings(names)
		b, _ := json.Marshal(map[string]any{"id": req.ID, "ok": true, "result": names})
		return b
	}
	if h == nil {
		return fail("no_method", fmt.Sprintf("%s has no script method %q", m.Name, req.Method))
	}
	if req.Kwargs == nil {
		req.Kwargs = map[string]json.RawMessage{}
	}
	result, err := func() (res any, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic in %s: %v", req.Method, r)
			}
		}()
		return h(&ScriptCall{Method: req.Method, Args: req.Args, Kwargs: req.Kwargs, Script: req.Script, Server: req.Server, At: time.Now()})
	}()
	if err != nil {
		var se *ScriptError
		if errors.As(err, &se) {
			return fail(se.Code, se.Message)
		}
		return fail("error", err.Error())
	}
	b, err := json.Marshal(map[string]any{"id": req.ID, "ok": true, "result": result})
	if err != nil {
		return fail("error", "result is not JSON: "+err.Error())
	}
	return b
}

// Raw is argument i, or the keyword key when there is no argument i ("" skips the keyword).
func (c *ScriptCall) Raw(i int, key string) (json.RawMessage, bool) {
	if i >= 0 && i < len(c.Args) {
		return c.Args[i], true
	}
	if key != "" {
		if v, ok := c.Kwargs[key]; ok {
			return v, true
		}
	}
	return nil, false
}

// Has reports whether argument i or keyword key was given (and is not null).
func (c *ScriptCall) Has(i int, key string) bool {
	v, ok := c.Raw(i, key)
	return ok && string(v) != "null"
}

// Decode reads argument i (or keyword key) into v. Missing gives a ScriptError "bad_args".
func (c *ScriptCall) Decode(i int, key string, v any) error {
	raw, ok := c.Raw(i, key)
	if !ok {
		return ScriptErrorf("bad_args", "%s: missing %s", c.Method, argName(i, key))
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return ScriptErrorf("bad_args", "%s: %s: %v", c.Method, argName(i, key), err)
	}
	return nil
}

// String reads a string argument.
func (c *ScriptCall) String(i int, key string) (string, error) {
	var s string
	err := c.Decode(i, key, &s)
	return s, err
}

// Player reads a player argument: the SDK's player object, a UUID string or a name. It returns the UUID
// when there is one, else the name as given (the module resolves names it knows).
func (c *ScriptCall) Player(i int, key string) (string, error) {
	raw, ok := c.Raw(i, key)
	if !ok {
		return "", ScriptErrorf("bad_args", "%s: missing %s", c.Method, argName(i, key))
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s = strings.TrimSpace(s); s != "" {
			return s, nil
		}
	}
	var p struct{ UUID, Name string }
	if json.Unmarshal(raw, &p) == nil {
		if p.UUID != "" {
			return p.UUID, nil
		}
		if p.Name != "" {
			return p.Name, nil
		}
	}
	return "", ScriptErrorf("bad_args", "%s: %s is not a player", c.Method, argName(i, key))
}

func argName(i int, key string) string {
	if key != "" {
		return key
	}
	return fmt.Sprintf("argument %d", i+1)
}
