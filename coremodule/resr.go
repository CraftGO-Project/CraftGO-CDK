package coremodule

import (
	"fmt"
	"sync"

	"github.com/vmihailenco/msgpack/v5"

	pb "github.com/CraftGO-Project/CraftGO-CoreServer/proto/coremodule/v1"
)

// Resr reaches into the game servers through RESR, which every CraftGO-Framework runs
// (CraftGO-Docs D28): game events (join, quit, block_break, interact, chat, bukkit:<Event> ...)
// arrive here, and actions (messages, items, commands ...) go back to the server the player
// is on. It speaks the same wire protocol as the Python and JS RESR SDKs (resr:* keys).
//
//	r := m.Resr()
//	r.On("join", func(e *ResrEvent) { e.Player.Msg("&aWelcome " + e.Player.Name) })
//	m.Run()
//
// Rules are shared by every server (resr:rules:@all) and stay registered after the module
// stops, like the SDKs' rules. A rule makes servers send that event to every listener, so a
// handler may see events another client asked for: check e.Data when it matters.
type Resr struct {
	m *Module

	mu       sync.Mutex
	servers  []string
	handlers map[string][]func(*ResrEvent)
	rules    map[string]bool
}

// ResrEvent is one game event (RESR wire protocol v2).
type ResrEvent struct {
	ID     string         `msgpack:"id"`
	Event  string         `msgpack:"event"`
	Server string         `msgpack:"server"`
	TS     int64          `msgpack:"ts"`
	Player *ResrPlayer    `msgpack:"player"`
	Loc    map[string]any `msgpack:"loc"`
	At     map[string]any `msgpack:"at"`
	Data   map[string]any `msgpack:"data"`
}

// ResrPlayer is the player an event is about; its actions go to the event's server.
type ResrPlayer struct {
	UUID string `msgpack:"uuid"`
	Name string `msgpack:"name"`

	r      *Resr
	server string
}

// Resr returns the module's RESR client (one per module).
func (m *Module) Resr() *Resr {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resr == nil {
		m.resr = &Resr{m: m, handlers: map[string][]func(*ResrEvent){}, rules: map[string]bool{}}
	}
	return m.resr
}

// On calls f for every event of that kind from any server ("join", "quit", "chat",
// "block_break", "interact", "bukkit:PlayerDeathEvent" ...). filters narrow which events the
// servers send, as in the RESR rule format (e.g. On("block_break", f, "DIAMOND_ORE")).
// Handlers run one at a time on Run's goroutine.
func (r *Resr) On(event string, f func(*ResrEvent), filters ...string) error {
	rule := event
	if len(filters) == 0 {
		rule += ":*"
	}
	for _, x := range filters {
		rule += ":" + x
	}
	if err := r.subscribeServers(); err != nil {
		return err
	}
	r.mu.Lock()
	r.handlers[event] = append(r.handlers[event], f)
	known := r.rules[rule]
	r.rules[rule] = true
	r.mu.Unlock()
	if known {
		return nil
	}
	ctx, cancel := r.m.call()
	defer cancel()
	_, err := r.m.core.ResrRules(ctx, &pb.ResrRulesRequest{Add: []string{rule}})
	return err
}

// subscribeServers listens to resr:events:<id> of every configured server, once.
func (r *Resr) subscribeServers() error {
	r.mu.Lock()
	done := r.servers != nil
	r.mu.Unlock()
	if done {
		return nil
	}
	ctx, cancel := r.m.call()
	resp, err := r.m.core.ResrRules(ctx, &pb.ResrRulesRequest{})
	cancel()
	if err != nil {
		return fmt.Errorf("resr: %w (CoreServer older than CoreModule API 2?)", err)
	}
	r.mu.Lock()
	r.servers = append([]string{}, resp.Servers...)
	r.mu.Unlock()
	for _, id := range resp.Servers {
		if err := r.m.Subscribe("resr:events:"+id, r.deliver); err != nil {
			return err
		}
	}
	return nil
}

func (r *Resr) deliver(payload []byte) {
	var e ResrEvent
	if err := msgpack.Unmarshal(payload, &e); err != nil {
		r.m.Log("warn", "resr: undecodable event (%d bytes): %v", len(payload), err)
		return
	}
	if e.Player != nil {
		e.Player.r, e.Player.server = r, e.Server
	}
	r.mu.Lock()
	hs := r.handlers[e.Event]
	r.mu.Unlock()
	for _, h := range hs {
		h(&e)
	}
}

// Action sends one RESR action to a server ("*" = every server). uuid may be "" for actions
// without a player (BROADCAST_MESSAGE, console RUN_COMMAND ...).
func (r *Resr) Action(server, uuid, action string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	body := map[string]any{"action": action, "payload": payload}
	if uuid != "" {
		body["uuid"] = uuid
	}
	b, err := msgpack.Marshal(body)
	if err != nil {
		return err
	}
	channel := "resr:actions:" + server
	if server == "*" {
		channel = "resr:actions:@all"
	}
	return r.m.Publish(channel, b)
}

// Broadcast sends a chat line to everyone on server ("*" = every server). & colour codes work.
func (r *Resr) Broadcast(server, text string) error {
	return r.Action(server, "*", "BROADCAST_MESSAGE", map[string]any{"message": text})
}

// Command runs a console command on server.
func (r *Resr) Command(server, command string) error {
	return r.Action(server, "", "RUN_COMMAND", map[string]any{"command": command, "executor": "CONSOLE"})
}

// Msg sends the player a chat line (& colour codes and MiniMessage work).
func (p *ResrPlayer) Msg(text string) error {
	return p.Action("SEND_MESSAGE", map[string]any{"message": text})
}

// ActionBar shows text above the player's hotbar.
func (p *ResrPlayer) ActionBar(text string) error {
	return p.Action("SEND_ACTIONBAR", map[string]any{"message": text})
}

// Give puts items in the player's inventory (the rest drops at their feet).
func (p *ResrPlayer) Give(material string, amount int) error {
	return p.Action("GIVE_ITEM", map[string]any{"material": material, "amount": amount})
}

// Run makes the player run a command.
func (p *ResrPlayer) Run(command string) error {
	return p.Action("RUN_COMMAND", map[string]any{"command": command, "executor": "PLAYER"})
}

// Action sends any RESR action for this player to the server the event came from.
func (p *ResrPlayer) Action(action string, payload map[string]any) error {
	if p.r == nil {
		return fmt.Errorf("resr: player without a server")
	}
	return p.r.Action(p.server, p.UUID, action, payload)
}
