package pair

import (
	"os"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// The MAC addresses at which a TV took its key are kept beside the key (#901). A TV has another on a cable than
// on Wi-Fi, and behind a repeater it has the repeater's, while it says only its Wi-Fi's of itself, and to anyone.
// They're kept for that key alone: where another device gave a key of its own says nothing about the TV's.

// mostMACs are how many are kept, the latest: a TV in a home with several access points may have a few.
const mostMACs = 8

func macsFile(keyFile string) string { return keyFile + ".macs" }

// MACs are the MAC addresses (config.NormMAC) at which the TV took key, the latest last.
func MACs(keyFile, key string) []string {
	data, _ := os.ReadFile(macsFile(keyFile))
	words := strings.Fields(string(data))
	if len(words) == 0 || words[0] != about(key, "") {
		return nil
	}
	return words[1:]
}

// TookAt notes that the TV took key at these too, or that the user said it's the TV that's there.
func TookAt(keyFile, key string, macs ...string) error {
	all := MACs(keyFile, key)
	for _, mac := range macs {
		all = append(slices.DeleteFunc(all, func(was string) bool { return was == mac }), mac)
	}
	all = all[max(0, len(all)-mostMACs):]
	return config.WritePrivate(macsFile(keyFile), []byte(about(key, "")+" "+strings.Join(all, " ")))
}

// MoveMACs is for a key that's moved to another file.
func MoveMACs(from, to string) { os.Rename(macsFile(from), macsFile(to)) }
