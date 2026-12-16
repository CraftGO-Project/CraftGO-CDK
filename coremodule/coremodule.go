// Package coremodule is the CDK (CraftGO Core Development Kit, CraftGO-Docs D82): what a CoreModule
// imports (D18, D19). The CDK is the repository CraftGO-Project/CraftGO-CDK, Go module
// github.com/CraftGO-Project/CraftGO-CDK/v5, tagged vN.M.P: N is the CoreModule API (API below) and the
// /vN of the import path, M and P are CDK-only releases, which need no new CoreServer. A CoreModule is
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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	pb "github.com/CraftGO-Project/CraftGO-CDK/v5/proto/coremodule/v1"
)

// API is the CoreModule API version this CDK speaks: the major version N of its tag vN.M.P (2: RESR, see Resr; 3: module calls and
// events, see calls.go; 4: the bundled server plugin, see ServerPlugin; 5: game server commands,
// see Resr.RegisterCommand, and resource packs, see SendResourcePack). A CoreServer that speaks an older API refuses the module at Connect.
const API = 5

type (
	Player         = pb.Player
	PlayerEvent    = pb.PlayerEvent
	TrackingChange = pb.TrackingChange
	Entity         = pb.Entity
	// ResourcePackStatus is a client's answer to a pack: Player, Pack (UUID) and Status, one of
	// "accepted", "downloaded", "loaded", "declined", "failed", "invalid_url", "reload_failed", "discarded".
	ResourcePackStatus = pb.ResourcePackStatus
)

// ResourcePack is a pack to offer with SendResourcePack.
type ResourcePack struct {
	ID       string // UUID; sending the same ID again replaces that pack on the client
	URL      string // where the client downloads the zip (http or https)
	SHA1     string // 40 hex characters of the zip's SHA-1
	Required bool   // the client must accept or is disconnected
	Prompt   string // text on the client's prompt; "" = the client's default
}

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
	onPack   []func(*ResourcePackStatus)
	onMsg    map[string][]func([]byte)
	tracking bool
	resr     *Resr
	handlers map[string]Handler
	onEvent  map[string][]func(*ModuleEvent)

	scriptHandlers map[string]ScriptHandler // HandleScript (scripts.go)
	scriptSlots    chan struct{}
}

// Option changes how Connect registers.
type Option func(*options)

type options struct {
	depends     []string
	softDepends []string
	tracking    bool
	updateRepo  string
	jarName     string
	jar         []byte
	jarErr      error
}

// UpdateFrom names the GitHub repository ("owner/name") whose releases carry this module's
// builds (D60). The web panel then shows new versions and updates the module in one click.
// A release needs an asset per platform named <anything>-<goos>-<goarch> (".exe" on Windows)
// and a SHA256SUMS (or checksums.txt) asset listing it; the tag is the version (v1.2.3).
func UpdateFrom(repo string) Option { return func(o *options) { o.updateRepo = repo } }

// ServerPlugin bundles this module's server-side half (CraftGO-Docs D63): the jar of a Framework module
// (CraftGO-Skill for CraftGO-SkillEngine, say). CoreServer keeps it and every game server's CraftGO-Framework
// loads it as a Framework module, so installing this CoreModule is the only install step: nothing goes into
// the game servers' plugins/ folders. A game server that is running when the jar changes needs a restart
// (the web panel says so on its card).
//
// fsys is usually an embed.FS of the folder the build copies the jar into; it must hold exactly one *.jar:
//
//	//go:embed serverplugin
//	var serverPlugin embed.FS
//	m, err := coremodule.Connect("skillengine", version, coremodule.ServerPlugin(serverPlugin))
//
// A folder without a jar (a build without the plugin, say) is not an error: the module then has none.
func ServerPlugin(fsys fs.FS) Option {
	return func(o *options) {
		var found []string
		o.jarErr = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(path), ".jar") {
				found = append(found, path)
			}
			return err
		})
		if o.jarErr != nil {
			return
		}
		switch len(found) {
		case 0:
			return
		case 1:
			o.jarName = pathpkg.Base(found[0])
			o.jar, o.jarErr = fs.ReadFile(fsys, found[0])
		default:
			o.jarErr = fmt.Errorf("ServerPlugin: %d jars found (%s); bundle exactly one", len(found), strings.Join(found, ", "))
		}
	}
}

// ServerPluginJar is ServerPlugin for a jar already in memory.
func ServerPluginJar(fileName string, data []byte) Option {
	return func(o *options) { o.jarName, o.jar = fileName, data }
}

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
	if o.jarErr != nil {
		_ = conn.Close()
		return nil, o.jarErr
	}
	req := &pb.RegisterRequest{Name: name, Version: version, Api: api, Depends: o.depends, SoftDepends: o.softDepends, UpdateRepo: o.updateRepo}
	if len(o.jar) > 0 {
		sum := sha256.Sum256(o.jar)
		req.ServerPlugin = &pb.ServerPlugin{FileName: o.jarName, Sha256: hex.EncodeToString(sum[:]), Size: int64(len(o.jar))}
	}
	res, err := m.core.Register(ctx, req)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("register: %w", err)
	}
	m.config = res.Config
	if res.UploadServerPlugin && len(o.jar) > 0 {
		if err := m.uploadServerPlugin(o.jar); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("upload server plugin: %w", err)
		}
	}
	return m, nil
}

func (m *Module) uploadServerPlugin(jar []byte) error {
	ctx, cancel := context.WithTimeout(m.ctx(), 2*time.Minute)
	defer cancel()
	up, err := m.core.UploadServerPlugin(ctx)
	if err != nil {
		return err
	}
	for off := 0; off < len(jar); off += 1 << 20 {
		end := min(off+1<<20, len(jar))
		if err := up.Send(&pb.ServerPluginChunk{Data: jar[off:end]}); err != nil {
			_, rerr := up.CloseAndRecv() // the real reason
			if rerr != nil {
				return rerr
			}
			return err
		}
	}
	_, err = up.CloseAndRecv()
	return err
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

// DataDir returns the module's own folder, CoreServer's plugins/<name>/, creating it if needed. Keep
// settings and small state there (coremodule-guide 6). It sits next to the executable, which CoreServer
// starts with plugins/ as its working directory, so do not build "plugins/<name>" by hand: that is
// plugins/plugins/<name>. The executable is named after its repository (CraftGO-<Name>), never <name>.
// A CDK helper: it needs nothing new from CoreServer (CraftGO-Docs D82).
func (m *Module) DataDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir := filepath.Join(filepath.Dir(exe), m.Name)
	if fi, err := os.Stat(dir); err == nil && !fi.IsDir() {
		return "", fmt.Errorf("plugins/%s is a file (the executable?); name the executable after the repository, e.g. CraftGO-<Name>", m.Name)
	}
	return dir, os.MkdirAll(dir, 0o755)
}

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

// OnResourcePack is called with every client's answer to a resource pack (from any module's
// SendResourcePack), one at a time like OnPlayer.
func (m *Module) OnResourcePack(f func(*ResourcePackStatus)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onPack = append(m.onPack, f)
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
		players, tracks, packs, msgs, events := m.onPlayer, m.onTrack, m.onPack, m.onMsg, m.onEvent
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
		case *pb.Event_ResourcePack:
			for _, f := range packs {
				f(k.ResourcePack)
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

// SendResourcePack offers a resource pack to the player through Gate (CraftGO-Docs D74). Gate keeps
// the pack across server switches and sends packs one at a time; the answers arrive on OnResourcePack.
// A pack whose SHA1 the client already applied is a no-op.
func (m *Module) SendResourcePack(player string, p ResourcePack) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.SendResourcePack(ctx, &pb.ResourcePackRequest{
		Player: player, Id: p.ID, Url: p.URL, Sha1: p.SHA1, Required: p.Required, Prompt: p.Prompt,
	})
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
