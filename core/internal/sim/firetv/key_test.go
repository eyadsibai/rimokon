//go:build linux || darwin

package firetv

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"math/big"
	"slices"
	"sync"
	"testing"
)

var simulatedKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})

// publicKeyOf is a key as adb sends it: 64 words, -1/n[0] mod 2^32, n, 2^4096 mod n, and the exponent, all
// with the smallest byte first, in base64.
func publicKeyOf(key *rsa.PrivateKey) []byte {
	number := func(n *big.Int) []byte {
		b := n.FillBytes(make([]byte, 256))
		slices.Reverse(b)
		return b
	}
	word := new(big.Int).Lsh(big.NewInt(1), 32)
	inverse := new(big.Int).Sub(word, new(big.Int).ModInverse(key.N, word))
	raw := binary.LittleEndian.AppendUint32(nil, 64)
	raw = binary.LittleEndian.AppendUint32(raw, uint32(inverse.Uint64()))
	raw = append(raw, number(key.N)...)
	raw = append(raw, number(new(big.Int).Exp(big.NewInt(2), big.NewInt(4096), key.N))...)
	raw = binary.LittleEndian.AppendUint32(raw, uint32(key.E))
	return []byte(base64.StdEncoding.EncodeToString(raw) + " simulated\x00")
}

func TestDecodeKey(t *testing.T) {
	good := publicKeyOf(simulatedKey())
	if k, err := decodeKey(good); err != nil || k.N.Cmp(simulatedKey().N) != 0 || k.E != 65537 {
		t.Fatalf("%v, %v", k, err)
	}
	raw, _ := base64.StdEncoding.DecodeString(string(good[:len(good)-len(" simulated\x00")]))
	with := func(at int) []byte {
		b := slices.Clone(raw)
		b[at] ^= 1
		return []byte(base64.StdEncoding.EncodeToString(b) + "\x00")
	}
	for name, bad := range map[string][]byte{
		"no NUL": good[:len(good)-1], "nothing": {}, "only a NUL": {0}, "not base64": []byte("garbled public key\x00"), "short": good[20:],
		"another size": with(0), "a wrong inverse": with(4), "an even modulus": with(8), "a wrong 2^4096": with(264), "a wrong exponent": with(520),
	} {
		if _, err := decodeKey(bad); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}
