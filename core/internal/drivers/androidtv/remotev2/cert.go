package remotev2

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"io/fs"
	"math/big"
	"os"
	"strings"
	"time"
)

// ErrNotPaired is a client with no usable identity (no certificate, or one without its
// key), or one the TV no longer knows: pair first.
var ErrNotPaired = errors.New("not paired")

// MakeIdentity creates a 2048-bit RSA key and a self-signed certificate. Use name for the common name
// and DNS name. Keep the PKCS#1 key format so paired clients can read it.
func MakeIdentity(name string) (certPEM, keyPEM []byte, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}
	san, err := dnsNameExtension(name)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC()
	subject := pkix.Name{CommonName: name}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1000),
		Subject:      subject,
		Issuer:       subject,
		NotBefore:    now,
		NotAfter:     now.Add(10 * 365 * 24 * time.Hour),
		// Keep the noncritical CA constraint before the DNS name. The default encoder
		// would mark the constraint critical and put it last.
		ExtraExtensions:    []pkix.Extension{basicConstraints, san},
		SignatureAlgorithm: x509.SHA256WithRSA,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	return certPEM, keyPEM, nil
}

// basicConstraints is the extension BasicConstraints(ca=True, path_length=0), not
// critical: SEQUENCE { BOOLEAN TRUE, INTEGER 0 }.
var basicConstraints = pkix.Extension{
	Id:    asn1.ObjectIdentifier{2, 5, 29, 19},
	Value: []byte{0x30, 0x06, 0x01, 0x01, 0xff, 0x02, 0x01, 0x00},
}

// dnsNameExtension is SubjectAlternativeName with one DNS name, not critical.
func dnsNameExtension(name string) (pkix.Extension, error) {
	v, err := asn1.Marshal([]asn1.RawValue{{Tag: 2, Class: asn1.ClassContextSpecific, Bytes: []byte(name)}})
	return pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: v}, err
}

// LoadIdentity reads the client's certificate and key. Missing, or not a pair this client
// can use (a certificate without its key, say), is ErrNotPaired.
func LoadIdentity(certFile, keyFile string) (tls.Certificate, error) {
	id, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return tls.Certificate{}, ErrNotPaired
	}
	if _, ok := id.PrivateKey.(*rsa.PrivateKey); !ok {
		return tls.Certificate{}, ErrNotPaired // the pairing secret is made from an RSA key
	}
	return id, nil
}

// EnsureIdentity creates the files if they are missing, incomplete or mismatched. made reports whether
// it did so. Propagate other read errors so a temporary fault cannot replace the identity paired TVs
// know. Under the caller's lock, remove the certificate, save the key, then save the certificate. That
// way a certificate can never appear with the wrong key. write must keep both files private.
func EnsureIdentity(certFile, keyFile, name string, write func(path string, data []byte) error) (made bool, err error) {
	usable, err := identityUsable(certFile, keyFile)
	if err != nil || usable {
		return false, err
	}
	certPEM, keyPEM, err := MakeIdentity(name)
	if err != nil {
		return false, err
	}
	if err := os.Remove(certFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := write(keyFile, keyPEM); err != nil {
		return false, err
	}
	if err := write(certFile, certPEM); err != nil {
		return false, err
	}
	return true, nil
}

// identityUsable says whether the identity in these files can be used (LoadIdentity
// would take it): false, with no error, when a file is missing or the pair isn't one
// this client can use; an error when a file is there but can't be read.
func identityUsable(certFile, keyFile string) (bool, error) {
	var data [2][]byte
	for i, f := range []string{certFile, keyFile} {
		b, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		data[i] = b
	}
	id, err := tls.X509KeyPair(data[0], data[1])
	if err != nil {
		return false, nil
	}
	_, isRSA := id.PrivateKey.(*rsa.PrivateKey)
	return isRSA, nil
}

// The subject's common name (2.5.4.3), and dnQualifier (2.5.4.46), where some TVs put
// their name.
var (
	oidCommonName  = asn1.ObjectIdentifier{2, 5, 4, 3}
	oidDNQualifier = asn1.ObjectIdentifier{2, 5, 4, 46}
)

// firstAttr is the subject's first attribute of type oid, as cryptography's
// get_attributes_for_oid(oid)[0] (Go's Subject.CommonName would be the last).
func firstAttr(cert *x509.Certificate, oid asn1.ObjectIdentifier) string {
	for _, a := range cert.Subject.Names {
		if a.Type.Equal(oid) {
			if s, ok := a.Value.(string); ok {
				return s
			}
			return ""
		}
	}
	return ""
}

// NameAndMAC reads the TV's name and MAC address from either of these certificate formats.
//
//	NVIDIA SHIELD: CN=atvremote/darcy/darcy/SHIELD Android TV/XX:XX:XX:XX:XX:XX
//	Nexus Player:  dnQualifier=fugu/fugu/Nexus Player, CN=atvremote/XX:XX:XX:XX:XX:XX
//
// The name is the dnQualifier's last part, else the CN's second-to-last, else the whole
// CN; the MAC is the CN's last part. Either can be "" on a certificate that has neither.
func NameAndMAC(cert *x509.Certificate) (name, mac string) {
	cn, dnq := firstAttr(cert, oidCommonName), firstAttr(cert, oidDNQualifier)
	cnParts := strings.Split(cn, "/")
	switch {
	case dnq != "":
		parts := strings.Split(dnq, "/")
		name = parts[len(parts)-1]
	case len(cnParts) > 1:
		name = cnParts[len(cnParts)-2]
	default:
		name = cn
	}
	return name, cnParts[len(cnParts)-1]
}

// publicNumbers returns the RSA modulus and exponent in big-endian order without leading zeros.
func publicNumbers(k *rsa.PublicKey) (n, e []byte) {
	return k.N.Bytes(), big.NewInt(int64(k.E)).Bytes()
}
