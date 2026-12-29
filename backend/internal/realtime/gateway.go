// Package realtime is the Socket.IO gateway the apps keep open to get live
// updates instead of polling.
//
// Apps connect to /socket.io/ with their access token in the handshake
// (`auth: { token }`). On connect a socket joins its own rooms:
//
//	user:{id}             every user
//	rider:{id}            riders
//	restaurant:{id}       restaurant owners and staff, one per restaurant they work for
//	admin                 admins
//
// and can ask to follow one order with `order:watch` (checked against the
// order service, so a user only follows orders they're allowed to see).
//
// The gateway consumes Kafka and pushes small "something changed" messages:
//
//	order:updated    { order_id, code, status, rider_id?, at }  -> order, restaurant, customer, rider, admin rooms
//	offers:changed   { order_id, reason, at }                   -> rider room
//	rider:location   { order_id, lat, lng, at }                 -> order room
//
// Messages never carry addresses, phone numbers or OTPs: apps refetch the
// order over HTTP, where each party gets only its own view.
//
// With the Redis adapter, several gateway instances share rooms, so the
// Kafka consumer group can run on any of them.
package realtime

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/zishang520/socket.io/servers/socket/v3"
	"github.com/zishang520/socket.io/v3/pkg/types"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// OrderAccess decides whether the holder of token may follow an order.
type OrderAccess interface {
	CanWatch(ctx context.Context, token string, orderID uuid.UUID) (bool, error)
}

// Gateway owns the Socket.IO server.
type Gateway struct {
	io       *socket.Server
	opts     *socket.ServerOptions
	verifier *auth.Verifier
	access   OrderAccess
	log      *slog.Logger
}

// Options configure the gateway.
type Options struct {
	// Adapter shares rooms between instances (the Redis adapter). Nil keeps
	// rooms in memory, which is fine for one instance.
	Adapter socket.AdapterConstructor
	// CORSOrigins lists web origins allowed to connect (the dashboards in dev).
	CORSOrigins []string
}

// Room names.
func RoomUser(id uuid.UUID) socket.Room       { return socket.Room("user:" + id.String()) }
func RoomRider(id uuid.UUID) socket.Room      { return socket.Room("rider:" + id.String()) }
func RoomRestaurant(id uuid.UUID) socket.Room { return socket.Room("restaurant:" + id.String()) }
func RoomOrder(id uuid.UUID) socket.Room      { return socket.Room("order:" + id.String()) }

// RoomAdmin is joined by every admin.
const RoomAdmin socket.Room = "admin"

// New builds the gateway. Mount Handler() at /socket.io/.
func New(v *auth.Verifier, access OrderAccess, o Options, log *slog.Logger) *Gateway {
	opts := socket.DefaultServerOptions()
	opts.SetServeClient(false)
	opts.SetPingInterval(25 * time.Second)
	opts.SetPingTimeout(20 * time.Second)
	opts.SetMaxHttpBufferSize(16 << 10) // clients only send tiny messages
	if len(o.CORSOrigins) > 0 {
		opts.SetCors(&types.Cors{Origin: o.CORSOrigins, Credentials: true})
	}
	if o.Adapter != nil {
		opts.SetAdapter(o.Adapter)
	}
	g := &Gateway{io: socket.NewServer(nil, opts), opts: opts, verifier: v, access: access, log: log}
	g.io.Use(g.authenticate)
	_ = g.io.On("connection", func(args ...any) { g.onConnect(args[0].(*socket.Socket)) })
	return g
}

// Handler serves the Socket.IO protocol (polling and WebSocket).
func (g *Gateway) Handler() http.Handler { return g.io.ServeHandler(g.opts) }

// Close disconnects every socket.
func (g *Gateway) Close() { g.io.Close(nil) }

type session struct {
	claims *auth.Claims
	token  string
}

func (g *Gateway) authenticate(s *socket.Socket, next func(*socket.ExtendedError)) {
	tok, _ := s.Handshake().Auth["token"].(string)
	c, err := g.verifier.Verify(tok, auth.AudienceAccess)
	if err != nil {
		next(socket.NewExtendedError("unauthorized", map[string]any{"code": "unauthenticated"}))
		return
	}
	s.SetData(&session{claims: c, token: tok})
	next(nil)
}

func (g *Gateway) onConnect(s *socket.Socket) {
	sess := s.Data().(*session)
	c := sess.claims
	uid, err := c.UserID()
	if err != nil {
		s.Disconnect(true)
		return
	}
	rooms := []socket.Room{RoomUser(uid)}
	for _, r := range c.Roles {
		switch r.Name {
		case auth.RoleRider:
			rooms = append(rooms, RoomRider(uid))
		case auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff:
			if r.Scope != nil {
				rooms = append(rooms, RoomRestaurant(*r.Scope))
			}
		case auth.RoleAdmin, auth.RoleStaffOps, auth.RoleStaffSupport:
			rooms = append(rooms, RoomAdmin)
		}
	}
	s.Join(rooms...)

	// The socket lives no longer than its token. The app reconnects with a
	// fresh one (socket.io-client calls its auth function again).
	if c.ExpiresAt != nil {
		t := time.AfterFunc(time.Until(c.ExpiresAt.Time), func() { s.Disconnect(true) })
		_ = s.On("disconnect", func(...any) { t.Stop() })
	}

	_ = s.On("order:watch", func(args ...any) { g.watch(s, sess, args) })
	_ = s.On("order:unwatch", func(args ...any) {
		if id, ok := orderArg(args); ok {
			s.Leave(RoomOrder(id))
		}
		reply(args, map[string]any{"ok": true})
	})
}

func (g *Gateway) watch(s *socket.Socket, sess *session, args []any) {
	id, ok := orderArg(args)
	if !ok {
		reply(args, map[string]any{"ok": false, "error": "invalid_request"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	allowed, err := g.access.CanWatch(ctx, sess.token, id)
	if err != nil {
		g.log.Warn("realtime: watch check failed", "order_id", id, "err", err)
		reply(args, map[string]any{"ok": false, "error": "unavailable"})
		return
	}
	if !allowed {
		reply(args, map[string]any{"ok": false, "error": "forbidden"})
		return
	}
	s.Join(RoomOrder(id))
	reply(args, map[string]any{"ok": true})
}

// orderArg reads { order_id } from the first argument.
func orderArg(args []any) (uuid.UUID, bool) {
	if len(args) == 0 {
		return uuid.Nil, false
	}
	m, ok := args[0].(map[string]any)
	if !ok {
		return uuid.Nil, false
	}
	s, _ := m["order_id"].(string)
	id, err := uuid.Parse(s)
	return id, err == nil
}

// reply calls the client's acknowledgement callback if it sent one.
func reply(args []any, v any) {
	if len(args) == 0 {
		return
	}
	if ack, ok := args[len(args)-1].(socket.Ack); ok {
		ack([]any{v}, nil)
	}
}
