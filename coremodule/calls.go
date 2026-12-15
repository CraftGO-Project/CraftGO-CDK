package coremodule

// Module-to-module calls and events (CoreModuleApi 3, CraftGO-Docs D30). Core passes bytes;
// the module that offers a method or topic defines its payload (and usually ships a small
// client package, like SkillEngine's skillengine/client).
//
//	m.Handle("greet", func(c *coremodule.Call) ([]byte, error) { return []byte("hi " + c.From), nil })
//	out, err := m.Call(ctx, "other", "greet", nil)       // in another module
//	m.Listen("skillengine", "hit", func(e *coremodule.ModuleEvent) { ... })
//	m.Emit("something.happened", payload)

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/CraftGO-Project/CraftGO-CoreServer/sdk/proto/coremodule/v1"
)

type ModuleEvent = pb.ModuleEvent

// Call is a call another module (or Core's admin API: From == "core") made to this module.
type Call struct {
	From     string
	Method   string
	Payload  []byte
	Deadline time.Time
}

// Handler answers a Call. Return an error made with Errorf to choose the caller's status code.
type Handler func(c *Call) ([]byte, error)

// Errorf makes an error that reaches the caller with this gRPC status code.
func Errorf(code codes.Code, format string, args ...any) error {
	return status.Errorf(code, format, args...)
}

// Handle answers method (before Run). Calls run on their own goroutines.
func (m *Module) Handle(method string, h Handler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[method] = h
}

func (m *Module) serve(c *pb.IncomingCall) {
	m.mu.Lock()
	h := m.handlers[c.Method]
	m.mu.Unlock()
	reply := &pb.ReplyRequest{CallId: c.CallId}
	if h == nil {
		reply.Error, reply.Code = "no method "+c.Method, uint32(codes.Unimplemented)
	} else {
		out, err := func() (out []byte, err error) {
			defer func() {
				if r := recover(); r != nil {
					err = Errorf(codes.Internal, "panic in %s: %v", c.Method, r)
				}
			}()
			return h(&Call{From: c.From, Method: c.Method, Payload: c.Payload,
				Deadline: time.Now().Add(time.Duration(c.DeadlineMs) * time.Millisecond)})
		}()
		if err != nil {
			reply.Error, reply.Code = err.Error(), uint32(codes.Unknown)
			if st, ok := status.FromError(err); ok {
				reply.Error, reply.Code = st.Message(), uint32(st.Code())
			}
		} else {
			reply.Payload = out
		}
	}
	ctx, cancel := m.call()
	defer cancel()
	_, _ = m.core.Reply(ctx, reply)
}

// Call calls method of module target and waits for the answer (timeout: ctx's deadline,
// else 2 s; at most 10 s). Errors carry gRPC codes: Unavailable when target is not running,
// DeadlineExceeded when it did not answer, or the code the target's handler chose.
func (m *Module) Call(ctx context.Context, target, method string, payload []byte) ([]byte, error) {
	timeout := 2 * time.Second
	if d, ok := ctx.Deadline(); ok {
		timeout = time.Until(d)
		if timeout <= 0 {
			return nil, status.Error(codes.DeadlineExceeded, "deadline already passed")
		}
	}
	cctx, cancel := context.WithTimeout(m.withToken(ctx), timeout+time.Second)
	defer cancel()
	r, err := m.core.Call(cctx, &pb.CallRequest{Target: target, Method: method, Payload: payload,
		TimeoutMs: uint32(max(timeout/time.Millisecond, 1))})
	if err != nil {
		return nil, err
	}
	return r.Payload, nil
}

func (m *Module) withToken(ctx context.Context) context.Context {
	return metadataAppend(ctx, m.token)
}

// Emit sends an event (topic [a-z0-9_.-]{1,64}, payload at most 64 KiB) to every module that Listens.
func (m *Module) Emit(topic string, payload []byte) error {
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.Emit(ctx, &pb.EmitRequest{Topic: topic, Payload: payload})
	return err
}

func listenKey(module, topic string) string { return module + "\x00" + topic }

// Listen receives module's events on topic ("*" = all of them), on Run's goroutine.
func (m *Module) Listen(module, topic string, f func(*ModuleEvent)) error {
	k := listenKey(module, topic)
	m.mu.Lock()
	first := len(m.onEvent[k]) == 0
	m.onEvent[k] = append(m.onEvent[k], f)
	m.mu.Unlock()
	if !first {
		return nil
	}
	ctx, cancel := m.call()
	defer cancel()
	_, err := m.core.Listen(ctx, &pb.ListenRequest{Module: module, Topic: topic})
	return err
}

// AllocEntityIds reserves count ids for client-only entities (displays and the like). They never
// clash with a game server's entities or another module's.
func (m *Module) AllocEntityIds(count int) (first int32, err error) {
	if count < 1 {
		return 0, errors.New("count must be positive")
	}
	ctx, cancel := m.call()
	defer cancel()
	r, err := m.core.AllocEntityIds(ctx, &pb.AllocEntityIdsRequest{Count: uint32(count)})
	if err != nil {
		return 0, err
	}
	return r.First, nil
}

// SendPackets sends raw packets to several players in one call; each player's packets go out
// in one write, in order. Returns the players that were not online.
func (m *Module) SendPackets(byPlayer map[string][][]byte) ([]string, error) {
	req := &pb.SendPacketsRequest{}
	for p, list := range byPlayer {
		if len(list) > 0 {
			req.Players = append(req.Players, &pb.PlayerPackets{Player: p, Payloads: list})
		}
	}
	if len(req.Players) == 0 {
		return nil, nil
	}
	ctx, cancel := m.call()
	defer cancel()
	r, err := m.core.SendPackets(ctx, req)
	if err != nil {
		return nil, err
	}
	return r.Failed, nil
}
