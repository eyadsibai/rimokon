//go:build linux || darwin

package plex

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// CA is an authority of a test's own, which signs the certificates of the servers that speak https.
type CA struct {
	t    testing.TB
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// NewCA makes one.
func NewCA(t testing.TB) *CA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	as := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Simulated Plex"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, as, as, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &CA{t, cert, key}
}

// PEM is its own certificate, which who trusts it needs.
func (c *CA) PEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.cert.Raw})
}

// directPart is what follows the address in the names that Plex's own certificates are for: 192-168-1-10.<this>.plex.direct.
// Each server has one of its own (https://words.filippo.io/how-plex-is-doing-https-for-all-its-users/).
const directPart = "0123456789abcdef0123456789abcdef"

// sign makes a certificate for a server at host: a name, or an address and the plex.direct names.
func (c *CA) sign(host string) *tls.Certificate {
	c.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		c.t.Fatal(err)
	}
	now := time.Now()
	as := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), Subject: pkix.Name{CommonName: host}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(48 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if ip := net.ParseIP(host); ip != nil {
		as.IPAddresses, as.DNSNames = []net.IP{ip}, []string{"*." + directPart + ".plex.direct"}
	} else {
		as.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, as, c.cert, &key.PublicKey, c.key)
	if err != nil {
		c.t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// serve starts a server on a port of host (0: one nobody has), and says its address. With ca it speaks https.
func serve(t testing.TB, server *simkit.Server, host string, port int, ca *CA, h http.Handler) string {
	t.Helper()
	l, err := simkit.Listen(host, port)
	if err != nil {
		t.Fatal(err)
	}
	if ca == nil {
		server.ServeHandler(l, nil, h)
		return "http://" + l.Addr().String()
	}
	server.ServeHandler(l, ca.sign(host), h)
	return "https://" + l.Addr().String()
}

// Direct is a server's address by the name that Plex's certificate for it has.
func (s *Server) Direct() string {
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(s.url, "https://"))
	return "https://" + strings.ReplaceAll(host, ".", "-") + "." + directPart + ".plex.direct:" + port
}
