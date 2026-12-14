// Package coremodule is what a CoreModule imports (D18, D19). A CoreModule is
// an ordinary Go program put in CoreServer's plugins/ folder; CoreServer starts
// it and this package connects it back:
//
//	func main() {
//		m, err := coremodule.Connect("hello", "1.0.0")
//		if err != nil { log.Fatal(err) }
//		m.OnPlayer(func(e coremodule.PlayerEvent) {
//			if e.Kind == "switch" { _ = m.SendActionBar(e.Player.ID, "hi " + e.Player.Name) }
//		})
//		m.Run() // until CoreServer stops
//	}
//
// The module never sees Gate, Redis addresses or the database (D11).
package coremodule

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	pb "github.com/CraftGO-Project/CraftGO-CoreServer/proto/coremodule/v1"
)

// API is the CoreModule API version this SDK speaks (2: RESR, see Resr; 3: module calls and
// events, see calls.go).
const API = 3

type (
	Player         = pb.Player
	PlayerEvent    = pb.PlayerEvent
	TrackingChange = pb.TrackingChange
	Entity         = pb.Entity
)

// Module is a connected CoreModule.
type Module struct {
	Name, Version string

	conn   *grpc.ClientConn
	core   pb.CoreClient
	token  string
	config []byte

	mu       sync.Mutex
	onPlayer []func(*PlayerEvent)
	onTrack  []func(*TrackingChange)
	onMsg    map[string][]func([]byte)
	tracking bool
	resr     *Resr
	handlers map[string]Handler
	onEvent  map[string][]func(*ModuleEvent)
}

// Option changes how Connect registers.
type Option func(*options)

type options struct {
	depends     []string
	softDepends []string
	tracking    bool
	updateRepo  string
}

// UpdateFrom names the GitHub repository ("owner/name") whose releases carry this module's
// builds (D60). The web panel then shows new versions and updates the module in one click.
// A release needs an asset per platform named <anything>-<goos>-<goarch> (".exe" on Windows)
// and a SHA256SUMS (or checksums.txt) asset listing it; the tag is the version (v1.2.3).
func UpdateFrom(repo string) Option { return func(o *options) { o.updateRepo = repo } }

// DependsOn makes Core start this module only after the named modules run.
func DependsOn(names ...string) Option {
	return func(o *options) { o.depends = append(o.depends, names...) }
}

// SoftDependsOn starts this module after the named modules when they are there, and without
// them when they are not (API 3).
func SoftDependsOn(names ...string) Option {
	return func(o *options) { o.softDepends = append(o.softDepends, names...) }
}

// WithTracking asks for entity position changes (D27) on OnTracking.
func WithTracking() Option { return func(o *options) { o.tracking = true } }

// Connect reads CRAFTGO_CORE_ADDR and CRAFTGO_MODULE_TOKEN (set by CoreServer)
// and registers. It fails when the program was not started by CoreServer.
func Connect(name, version string, opts ...Option) (*Module, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	addr, token := os.Getenv("CRAFTGO_CORE_ADDR"), os.Getenv("CRAFTGO_MODULE_TOKEN")
	if addr == "" || token == "" {
		return nil, errors.New("not started by CoreServer: put this program in CoreServer's plugins/ folder")
	}
	target := addr
	if strings.HasPrefix(addr, "unix://") {
		target = "unix:" + strings.TrimPrefix(addr, "unix://")
	}
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	m := &Module{Name: name, Version: version, conn: conn, core: pb.NewCoreClient(conn), token: token,
		onMsg: map[string][]func([]byte){}, tracking: o.tracking,
		handlers: map[string]Handler{}, onEvent: map[string][]func(*ModuleEvent){}}
	ctx, cancel := context.WithTimeout(m.ctx(), 15*time.Second)
	defer cancel()
	api := int32(API)
	if v := os.Getenv("CRAFTGO_TEST_API"); v != "" { // tests of Core's version check only
		_, _ = fmt.Sscan(v, &api)
	}
	res, err := m.core.Register(ctx, &pb.RegisterRequest{Name: name, Version: version, Api: api, Depends: o.depends, SoftDepends: o.softDepends, UpdateRepo: o.updateRepo})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("register: %w", err)
	}
	m.config = res.Config
	return m, nil
}

func (m *Module) ctx() context.Context {
	return metadataAppend(context.Background(), m.token)
}

func metadataAppend(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "craftgo-module-token", token)
}

func (m *Module) call() (context.Context, context.CancelFunc) {
	return context.WithTimeout(m.ctx(), 30*time.Second)
}

// Config is plugins/<name>.yml (empty if there is none).
func (m *Module) Config() []byte { return m.config }

// OnPlayer is called for every join, server switch and leave, one at a time.
func (m *Module) OnPlayer(f func(*PlayerEvent)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onPlayer = append(m.onPlayer, f)
}

// OnTracking is called with entity position changes (needs WithTracking()).
func (m *Module) OnTracking(f func(*TrackingChange)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onTrack = append(m.onTrack, f)
}

// Subscribe listens to a Redis channel on the game servers' Redis.
func (m *Module) Subscribe(channel string, f func(payload []byte)) error {
	m.mu.Lock()
	first := len(m.onMsg[channel]) == 0
	m.onMsg[channel] = append(m.onMsg[channel], f)
	m.mu.Unlock()
	if !first {
		return nil
	}
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.Subscribe(ctx, &pb.SubscribeRequest{Channel: channel})
	return err
}

// Run delivers events until CoreServer says Shutdown (returns nil) or the connection ends.
func (m *Module) Run() error {
	defer m.conn.Close()
	stream, err := m.core.Events(m.ctx(), &pb.EventsRequest{Tracking: m.tracking})
	if err != nil {
		return err
	}
	for {
		e, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		m.mu.Lock()
		players, tracks, msgs, events := m.onPlayer, m.onTrack, m.onMsg, m.onEvent
		m.mu.Unlock()
		switch k := e.Kind.(type) {
		case *pb.Event_Player:
			for _, f := range players {
				f(k.Player)
			}
		case *pb.Event_Tracking:
			for _, f := range tracks {
				f(k.Tracking)
			}
		case *pb.Event_Message:
			for _, f := range msgs[k.Message.Channel] {
				f(k.Message.Payload)
			}
		case *pb.Event_Call:
			go m.serve(k.Call)
		case *pb.Event_ModuleEvent:
			ev := k.ModuleEvent
			for _, f := range events[listenKey(ev.Module, ev.Topic)] {
				f(ev)
			}
			for _, f := range events[listenKey(ev.Module, "*")] {
				f(ev)
			}
		case *pb.Event_Shutdown:
			return nil
		}
	}
}

func (m *Module) Players() ([]*Player, error) {
	ctx, cancel := m.call()
	defer cancel()
	r, err := m.core.Players(ctx, &pb.Empty{})
	if err != nil {
		return nil, err
	}
	return r.Players, nil
}

// SendPacket writes a raw packet (packet id varint + data) to the player's client.
func (m *Module) SendPacket(player string, payload []byte) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.SendPacket(ctx, &pb.SendPacketRequest{Player: player, Payload: payload})
	return err
}

func (m *Module) SendMessage(player, text string) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.SendMessage(ctx, &pb.TextRequest{Player: player, Text: text})
	return err
}

func (m *Module) SendActionBar(player, text string) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.SendActionBar(ctx, &pb.TextRequest{Player: player, Text: text})
	return err
}

func (m *Module) Kick(player, reason string) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.Kick(ctx, &pb.TextRequest{Player: player, Text: reason})
	return err
}

func (m *Module) Move(player, server string) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.Move(ctx, &pb.MoveRequest{Player: player, Server: server})
	return err
}

// Tracked lists the entities a game server streams (D27).
func (m *Module) Tracked(server string) ([]*Entity, error) {
	ctx, cancel := m.call()
	defer cancel()
	r, err := m.core.Tracked(ctx, &pb.TrackedRequest{Server: server})
	if err != nil {
		return nil, err
	}
	return r.Entities, nil
}

// Publish sends on every game server's Redis. channel must start with "craftgo:<name>:".
func (m *Module) Publish(channel string, payload []byte) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.Publish(ctx, &pb.PublishRequest{Channel: channel, Payload: payload})
	return err
}

// Log writes to CoreServer's log with this module's name.
func (m *Module) Log(level, format string, args ...any) {
	ctx, cancel := m.call()
	defer cancel()
	_, _ = m.core.Log(ctx, &pb.LogRequest{Level: level, Message: fmt.Sprintf(format, args...)})
}
