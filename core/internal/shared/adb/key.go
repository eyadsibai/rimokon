package adb

import (
	"crypto"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// keyBits is the only size that Android takes.
const keyBits = 2048

// Key is what a TV knows this computer by: it allows a key once, and then whoever signs with it.
type Key struct {
	private *rsa.PrivateKey
	public  []byte // as ADB has it (encode)
}

// NewKey makes one.
func NewKey() (*Key, error) {
	private, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return nil, fmt.Errorf("making an ADB key: %w", err)
	}
	return &Key{private, encode(&private.PublicKey)}, nil
}

const pemType = "PRIVATE KEY"

// PEM is the key for its file, in the form that the adb program's own has. ParseKey reads it.
func (k *Key) PEM() (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(k.private)
	if err != nil {
		return "", fmt.Errorf("writing an ADB key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: pemType, Bytes: der})), nil
}

// ParseKey reads what PEM wrote. Its errors never have a part of the file.
func ParseKey(text string) (*Key, error) {
	bad := errors.New("that isn't an ADB key")
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != pemType {
		return nil, bad
	}
	any, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, bad
	}
	private, ok := any.(*rsa.PrivateKey)
	if !ok || private.N.BitLen() != keyBits || private.E != 65537 {
		return nil, bad
	}
	return &Key{private, encode(&private.PublicKey)}, nil
}

// String keeps the key out of whatever prints a Key.
func (k *Key) String() string { return "an ADB key" }

// GoString is String for %#v.
func (k *Key) GoString() string { return k.String() }

// Fingerprint is what the TV shows of the key as it asks: its MD5, as Android writes that.
func (k *Key) Fingerprint() string {
	sum := md5.Sum(k.public)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// sign answers the TV's token.
func (k *Key) sign(token []byte) ([]byte, error) {
	return rsa.SignPKCS1v15(nil, k.private, crypto.SHA1, token)
}

// announced is the public key as the TV is given it: in base64, with a name after it, which no TV shows, and a NUL.
func (k *Key) announced() []byte {
	return []byte(base64.StdEncoding.EncodeToString(k.public) + " rimokon\x00")
}

// encode is a public key as Android's RSA code wants it: how many 32-bit words its modulus n has, -1/n[0] mod
// 2^32, n, 2^4096 mod n, and the exponent, each with the smallest byte first. The second and the fourth spare the
// TV some arithmetic. (AOSP: system/core/libcrypto_utils/android_pubkey.c)
func encode(key *rsa.PublicKey) []byte {
	words := func(n *big.Int) []byte {
		b := n.FillBytes(make([]byte, keyBits/8))
		slices.Reverse(b)
		return b
	}
	word := new(big.Int).Lsh(big.NewInt(1), 32)
	inverse := new(big.Int).Sub(word, new(big.Int).ModInverse(key.N, word))
	b := binary.LittleEndian.AppendUint32(nil, keyBits/32)
	b = binary.LittleEndian.AppendUint32(b, uint32(inverse.Uint64()))
	b = append(b, words(key.N)...)
	b = append(b, words(new(big.Int).Exp(big.NewInt(2), big.NewInt(2*keyBits), key.N))...)
	return binary.LittleEndian.AppendUint32(b, uint32(key.E))
}
