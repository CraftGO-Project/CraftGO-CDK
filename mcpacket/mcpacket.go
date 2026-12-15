// Package mcpacket encodes the clientbound play packets that CoreModules draw with through
// Gate (SendPacket/SendPackets): client-only display entities, particles and sounds. Shared by
// SkillEngine, MotionEngine and realtimeHUD (CraftGO-Docs specs/skillcore.md 6).
//
// Only Minecraft 1.21.11 (protocol 774) for now: Supported says whether a player's protocol can
// be drawn for. Every function returns one packet payload: packet id varint + data, the format
// SendPacket takes. Names may carry the "minecraft:" prefix or not.
package mcpacket

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

// Protocol774 is Minecraft 1.21.11.
const Protocol774 = 774

// Supported reports whether packets from this package fit a client speaking protocol.
func Supported(protocol int32) bool { return protocol == Protocol774 }

// Clientbound play packet ids, protocol 774.
const (
	idAddEntity      = 0x01
	idSyncPosition   = 0x23 // entity_position_sync
	idLevelParticles = 0x2e
	idRemoveEntities = 0x4b
	idSetMetadata    = 0x61
	idSoundEffect    = 0x73
)

// Sound categories (soundSource).
const (
	SoundMaster  = 0
	SoundHostile = 5
	SoundNeutral = 6
	SoundPlayer  = 7
	SoundAmbient = 8
)

type entityType struct {
	id            int32
	width, height float64
}

func strip(name string) string { return strings.TrimPrefix(name, "minecraft:") }

// ItemID is the item registry id (false if unknown).
func ItemID(name string) (int32, bool) { v, ok := items774[strip(name)]; return v, ok }

// BlockState is the block's default state id.
func BlockState(name string) (int32, bool) { v, ok := blocks774[strip(name)]; return v, ok }

// ParticleID is the particle type id.
func ParticleID(name string) (int32, bool) { v, ok := particles774[strip(name)]; return v, ok }

// EntityTypeID is the entity type id.
func EntityTypeID(name string) (int32, bool) { e, ok := entities774[strip(name)]; return e.id, ok }

// EntitySize is the vanilla hitbox width and height of an entity type (false if unknown).
func EntitySize(name string) (width, height float64, ok bool) {
	e, ok := entities774[strip(name)]
	return e.width, e.height, ok
}

// --- writer ---

type buf []byte

func (b *buf) varint(v int32) {
	u := uint32(v)
	for u >= 0x80 {
		*b = append(*b, byte(u)|0x80)
		u >>= 7
	}
	*b = append(*b, byte(u))
}
func (b *buf) byte1(v byte) { *b = append(*b, v) }
func (b *buf) boolean(v bool) {
	if v {
		b.byte1(1)
	} else {
		b.byte1(0)
	}
}
func (b *buf) i32(v int32)   { *b = binary.BigEndian.AppendUint32(*b, uint32(v)) }
func (b *buf) i64(v int64)   { *b = binary.BigEndian.AppendUint64(*b, uint64(v)) }
func (b *buf) f32(v float32) { *b = binary.BigEndian.AppendUint32(*b, math.Float32bits(v)) }
func (b *buf) f64(v float64) { *b = binary.BigEndian.AppendUint64(*b, math.Float64bits(v)) }
func (b *buf) str(s string) {
	b.varint(int32(len(s)))
	*b = append(*b, s...)
}
func (b *buf) angle(deg float32) {
	b.byte1(byte(int8(int(math.Floor(float64(deg)*256/360)) & 0xff)))
}

// nbtString is a network NBT string tag (unnamed root): a plain text component.
func (b *buf) nbtString(s string) {
	b.byte1(8)
	enc := modifiedUTF8(s)
	*b = binary.BigEndian.AppendUint16(*b, uint16(len(enc)))
	*b = append(*b, enc...)
}

func modifiedUTF8(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r == 0:
			out = append(out, 0xC0, 0x80)
		case r < 0x80:
			out = append(out, byte(r))
		case r < 0x800:
			out = append(out, byte(0xC0|r>>6), byte(0x80|r&0x3F))
		case r < 0x10000:
			out = append(out, byte(0xE0|r>>12), byte(0x80|(r>>6)&0x3F), byte(0x80|r&0x3F))
		default: // surrogate pair, each encoded as 3 bytes
			r -= 0x10000
			for _, s := range []rune{0xD800 + (r >> 10), 0xDC00 + (r & 0x3FF)} {
				out = append(out, byte(0xE0|s>>12), byte(0x80|(s>>6)&0x3F), byte(0x80|s&0x3F))
			}
		}
	}
	return out
}

func (b *buf) slot(item int32, count int32) {
	if count <= 0 {
		b.varint(0)
		return
	}
	b.varint(count)
	b.varint(item)
	b.varint(0) // components to add
	b.varint(0) // components to remove
}

func packet(id int32) *buf {
	b := make(buf, 0, 64)
	b.varint(id)
	return &b
}

// --- entities ---

// AddEntity spawns a client-only entity (no velocity).
func AddEntity(id int32, uuid [16]byte, typ int32, x, y, z float64, yaw, pitch float32) []byte {
	b := packet(idAddEntity)
	b.varint(id)
	*b = append(*b, uuid[:]...)
	b.varint(typ)
	b.f64(x)
	b.f64(y)
	b.f64(z)
	b.byte1(0) // velocity: low-precision vec3, all zero
	b.angle(pitch)
	b.angle(yaw)
	b.angle(yaw) // head yaw
	b.varint(0)  // object data
	return *b
}

// SyncPosition moves an entity (absolute position; displays interpolate over their
// pos_rot_interpolation_duration).
func SyncPosition(id int32, x, y, z float64, yaw, pitch float32) []byte {
	b := packet(idSyncPosition)
	b.varint(id)
	b.f64(x)
	b.f64(y)
	b.f64(z)
	b.f64(0)
	b.f64(0)
	b.f64(0)
	b.f32(yaw)
	b.f32(pitch)
	b.boolean(false)
	return *b
}

// RemoveEntities removes client-only entities.
func RemoveEntities(ids ...int32) []byte {
	b := packet(idRemoveEntities)
	b.varint(int32(len(ids)))
	for _, id := range ids {
		b.varint(id)
	}
	return *b
}

// Meta is one entity metadata entry; build them with the Meta* functions.
type Meta struct {
	index byte
	typ   int32
	write func(*buf)
}

// Metadata type ids, protocol 774.
const (
	metaByte       = 0
	metaVarInt     = 1
	metaFloat      = 3
	metaComponent  = 5
	metaItemStack  = 7
	metaBlockState = 14
	metaVector3    = 35
	metaQuaternion = 36
)

// Data component type ids, protocol 774.
const componentItemModel = 10

func MetaByte(index byte, v byte) Meta {
	return Meta{index, metaByte, func(b *buf) { b.byte1(v) }}
}
func MetaVarInt(index byte, v int32) Meta {
	return Meta{index, metaVarInt, func(b *buf) { b.varint(v) }}
}
func MetaFloat(index byte, v float32) Meta {
	return Meta{index, metaFloat, func(b *buf) { b.f32(v) }}
}
func MetaText(index byte, text string) Meta {
	return Meta{index, metaComponent, func(b *buf) { b.nbtString(text) }}
}
func MetaItem(index byte, item int32, count int32) Meta {
	return Meta{index, metaItemStack, func(b *buf) { b.slot(item, count) }}
}

// MetaItemModel is a one-item stack carrying the item_model data component: the client draws the
// resource pack's assets/<ns>/items/<path>.json ("ns:path") instead of the item's own model.
// MotionEngine draws model bones this way.
func MetaItemModel(index byte, item int32, model string) Meta {
	return Meta{index, metaItemStack, func(b *buf) {
		b.varint(1)
		b.varint(item)
		b.varint(1) // components to add
		b.varint(0) // components to remove
		b.varint(componentItemModel)
		b.str(model)
	}}
}

func MetaBlockState(index byte, state int32) Meta {
	return Meta{index, metaBlockState, func(b *buf) { b.varint(state) }}
}
func MetaVector3(index byte, v [3]float32) Meta {
	return Meta{index, metaVector3, func(b *buf) { b.f32(v[0]); b.f32(v[1]); b.f32(v[2]) }}
}
func MetaQuaternion(index byte, q [4]float32) Meta {
	return Meta{index, metaQuaternion, func(b *buf) { b.f32(q[0]); b.f32(q[1]); b.f32(q[2]); b.f32(q[3]) }}
}

// SetMetadata sets metadata entries of an entity.
func SetMetadata(id int32, entries ...Meta) []byte {
	b := packet(idSetMetadata)
	b.varint(id)
	for _, e := range entries {
		b.byte1(e.index)
		b.varint(e.typ)
		e.write(b)
	}
	b.byte1(0xff)
	return *b
}

// Display entity metadata indexes (item_display, block_display, text_display), protocol 774.
const (
	DisplayInterpolationDelay = 8
	DisplayTransformDuration  = 9
	DisplayPosRotDuration     = 10
	DisplayTranslation        = 11
	DisplayScale              = 12
	DisplayLeftRotation       = 13
	DisplayRightRotation      = 14
	DisplayBillboard          = 15 // 0 fixed, 1 vertical, 2 horizontal, 3 center
	DisplayBrightness         = 16
	DisplayViewRange          = 17
	DisplayShadowRadius       = 18
	DisplayGlowColor          = 22
	ItemDisplayItem           = 23
	ItemDisplayMode           = 24 // 0 none ... 8 fixed
	BlockDisplayState         = 23
	TextDisplayText           = 23
	TextDisplayBackground     = 25
)

// Quaternion for rotation by Euler angles in degrees (applied Y, then X, then Z).
func Quaternion(xDeg, yDeg, zDeg float64) [4]float32 {
	hx, hy, hz := xDeg*math.Pi/360, yDeg*math.Pi/360, zDeg*math.Pi/360
	sx, cx := math.Sin(hx), math.Cos(hx)
	sy, cy := math.Sin(hy), math.Cos(hy)
	sz, cz := math.Sin(hz), math.Cos(hz)
	// q = qy * qx * qz
	x := cy*sx*cz + sy*cx*sz
	y := sy*cx*cz - cy*sx*sz
	z := cy*cx*sz - sy*sx*cz
	w := cy*cx*cz + sy*sx*sz
	return [4]float32{float32(x), float32(y), float32(z), float32(w)}
}

// --- particles and sounds ---

// Particle is a particle type with the options some types need.
type Particle struct {
	Name    string
	Color   int32   // dust, dust_color_transition (from), entity_effect, tinted_leaves, flash, effect, instant_effect: 0xRRGGBB (ARGB for entity_effect)
	ToColor int32   // dust_color_transition
	Scale   float32 // dust, dust_color_transition (default 1)
	Block   string  // block, block_marker, falling_dust, dust_pillar, block_crumble
	Item    string  // item
	Power   float32 // effect, instant_effect, dragon_breath (default 1)
}

// Check says whether the particle and its options can be encoded.
func (p Particle) Check() error {
	_, err := p.data()
	return err
}

func (p Particle) data() (func(*buf), error) {
	name := strip(p.Name)
	id, ok := particles774[name]
	if !ok {
		return nil, fmt.Errorf("unknown particle %q", p.Name)
	}
	scale, power := p.Scale, p.Power
	if scale == 0 {
		scale = 1
	}
	if power == 0 {
		power = 1
	}
	head := func(b *buf) { b.varint(id) }
	switch name {
	case "block", "block_marker", "falling_dust", "dust_pillar", "block_crumble":
		st, ok := BlockState(p.Block)
		if !ok {
			return nil, fmt.Errorf("particle %s needs a known block (block: %q)", name, p.Block)
		}
		return func(b *buf) { head(b); b.varint(st) }, nil
	case "dust":
		return func(b *buf) { head(b); b.i32(p.Color); b.f32(scale) }, nil
	case "dust_color_transition":
		return func(b *buf) { head(b); b.i32(p.Color); b.i32(p.ToColor); b.f32(scale) }, nil
	case "entity_effect", "tinted_leaves", "flash":
		return func(b *buf) { head(b); b.i32(p.Color) }, nil
	case "effect", "instant_effect":
		return func(b *buf) { head(b); b.i32(p.Color); b.f32(power) }, nil
	case "dragon_breath":
		return func(b *buf) { head(b); b.f32(power) }, nil
	case "sculk_charge":
		return func(b *buf) { head(b); b.f32(0) }, nil
	case "shriek":
		return func(b *buf) { head(b); b.varint(0) }, nil
	case "item":
		it, ok := ItemID(p.Item)
		if !ok {
			return nil, fmt.Errorf("particle item needs a known item (item: %q)", p.Item)
		}
		return func(b *buf) { head(b); b.slot(it, 1) }, nil
	case "vibration", "trail":
		return nil, fmt.Errorf("particle %s is not supported", name)
	}
	return head, nil
}

// LevelParticles shows count particles around (x, y, z), spread by (dx, dy, dz) (count 0: one
// particle moving along (dx, dy, dz) at speed).
func LevelParticles(p Particle, x, y, z float64, dx, dy, dz, speed float32, count int32, longDistance bool) ([]byte, error) {
	data, err := p.data()
	if err != nil {
		return nil, err
	}
	b := packet(idLevelParticles)
	b.boolean(longDistance)
	b.boolean(false) // always show
	b.f64(x)
	b.f64(y)
	b.f64(z)
	b.f32(dx)
	b.f32(dy)
	b.f32(dz)
	b.f32(speed)
	b.i32(count)
	data(b)
	return *b, nil
}

// SoundEffect plays a sound (by its resource name, e.g. "minecraft:entity.blaze.shoot") at a position.
func SoundEffect(name string, category int32, x, y, z float64, volume, pitch float32, seed int64) []byte {
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	b := packet(idSoundEffect)
	b.varint(0) // inline sound event
	b.str(name)
	b.boolean(false) // no fixed range
	b.varint(category)
	b.i32(int32(math.Floor(x * 8)))
	b.i32(int32(math.Floor(y * 8)))
	b.i32(int32(math.Floor(z * 8)))
	b.f32(volume)
	b.f32(pitch)
	b.i64(seed)
	return *b
}
