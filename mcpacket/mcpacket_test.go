package mcpacket

import (
	"encoding/hex"
	"testing"
)

// Golden bytes were checked against minecraft-protocol's 1.21.11 deserializer (devenv/bot):
// each parses to the expected packet with nothing left over.
func TestGolden(t *testing.T) {
	item, _ := ItemID("fire_charge")
	typ, _ := EntityTypeID("minecraft:item_display")
	st, _ := BlockState("magma_block")
	paper, _ := ItemID("paper")
	cases := map[string][]byte{
		"0181a8d6b90701020300000000000000000000000000483ff80000000000004050000000000000c00a00000000000000f8404000":                                                     AddEntity(2000000001, [16]byte{1, 2, 3}, typ, 1.5, 64, -3.25, 90, -10),
		"6182a8d6b907170eb372170508000cecb998ebaa85ed8380203132ff":                                                                                                     SetMetadata(2000000002, MetaBlockState(BlockDisplayState, st), MetaText(TextDisplayText, "치명타 12")),
		"6183a8d6b907170701840801000a1e636f6e74656e74636f72653a6d6f74696f6e2f676f626c696e2f686561640b23000000003fc00000000000000d24000000003f3504f3000000003f3504f3ff": SetMetadata(2000000003, MetaItemModel(ItemDisplayItem, paper, "contentcore:motion/goblin/head"), MetaVector3(DisplayTranslation, [3]float32{0, 1.5, 0}), MetaQuaternion(DisplayLeftRotation, Quaternion(0, 90, 0))),
	}
	if item != 1218 || typ != 72 || st != 14643 {
		t.Fatalf("registry: item %d type %d state %d", item, typ, st)
	}
	for want, got := range cases {
		if hex.EncodeToString(got) != want {
			t.Errorf("got %x\nwant %s", got, want)
		}
	}
	if _, err := LevelParticles(Particle{Name: "vibration"}, 0, 0, 0, 0, 0, 0, 0, 1, false); err == nil {
		t.Error("vibration should be refused")
	}
	if w, h, ok := EntitySize("zombie"); !ok || w != 0.6 || h != 1.95 {
		t.Errorf("zombie size %v %v", w, h)
	}
}
