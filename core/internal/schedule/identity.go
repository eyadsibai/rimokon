package schedule

import (
	"encoding/json"
	"slices"
)

// Identity is the devices that something was started with or approved for, kept as text to compare with
// what the settings say later. What Rimokon learns by itself about the same device is no change: its
// MAC address, or a new address for the one with that MAC address (Target.Same).
type Identity struct {
	Settings string // a digest of all else that they were known by
	Devices  []Target
}

func (i Identity) String() string {
	text, _ := json.Marshal(i) // strings only
	return string(text)
}

// SameIdentity compares two of them. An empty one is unknown, and like no other.
func SameIdentity(was, now string) bool {
	return was == now && now != "" || compared(was, now, Target.Same)
}

// SameMACs says whether they're the same with every device's MAC address known, so whatever its address.
func SameMACs(was, now string) bool {
	return compared(was, now, func(a, b Target) bool { return a.MACRevision != "" && b.MACRevision != "" && a.Same(b) })
}

func compared(was, now string, same func(a, b Target) bool) bool {
	var a, b Identity
	if json.Unmarshal([]byte(was), &a) != nil || json.Unmarshal([]byte(now), &b) != nil {
		return false
	}
	return a.Settings != "" && a.Settings == b.Settings && slices.EqualFunc(a.Devices, b.Devices, same)
}
