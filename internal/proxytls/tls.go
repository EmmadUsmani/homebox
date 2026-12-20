// Package proxytls issues guest-facing leaves from owner-only host CAs.
package proxytls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Authority struct {
	Filename string
	Name     string
	Hosts    []string
}

func (a Authority) PublicCA(root string) ([]byte, error) {
	pair, err := a.hostCA(root)
	if err != nil {
		return nil, err
	}
	return encodePEM("CERTIFICATE", pair.Certificate[0]), nil
}

// Issue uses the owner-only CA to issue a gateway certificate.
func (a Authority) Issue(root string) (cert, key []byte, err error) {
	ca, err := a.hostCA(root)
	if err != nil {
		return nil, nil, err
	}
	leaf := &x509.Certificate{
		Subject:     pkix.Name{CommonName: a.Name},
		NotBefore:   time.Now().Add(-time.Minute),
		NotAfter:    time.Now().Add(30 * 24 * time.Hour),
		DNSNames:    a.Hosts,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	return makeCertificate(leaf, ca.Leaf, ca.PrivateKey)
}

func (a Authority) hostCA(root string) (tls.Certificate, error) {
	path := filepath.Join(root, a.Filename)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := a.createCA(path); err != nil && !errors.Is(err, os.ErrExist) {
			return tls.Certificate{}, err
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return tls.Certificate{}, fmt.Errorf("%s CA must be a regular mode-0600 file", a.Name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return tls.Certificate{}, err
	}
	pair, err := tls.X509KeyPair(data, data)
	if err != nil || pair.Leaf == nil || !pair.Leaf.IsCA {
		return tls.Certificate{}, fmt.Errorf("invalid %s CA", a.Name)
	}
	return pair, nil
}

func (a Authority) createCA(path string) error {
	ca := &x509.Certificate{
		Subject:               pkix.Name{CommonName: a.Name + " CA"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	cert, key, err := makeCertificate(ca, nil, nil)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".proxy-ca-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(cert, key...))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Link(file.Name(), path)
}

func makeCertificate(template, issuer *x509.Certificate, signer any) ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	if issuer == nil {
		issuer, signer = template, key
	}
	raw, err := x509.CreateCertificate(rand.Reader, template, issuer, &key.PublicKey, signer)
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return encodePEM("CERTIFICATE", raw), encodePEM("PRIVATE KEY", der), nil
}

func encodePEM(kind string, data []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data})
}
