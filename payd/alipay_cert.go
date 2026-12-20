package main

import (
	"bytes"
	"crypto/md5"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
	"time"
)

// Alipay ships the platform leaf and its intermediate in one file. Its root
// bundle also contains non-RSA roots (including SM2), unused for RSA2.
func alipayCertificates(raw string, roots bool) []*x509.Certificate {
	var certs []*x509.Certificate
	rest := bytes.TrimSpace([]byte(strings.TrimPrefix(raw, "\ufeff")))
	for len(rest) > 0 {
		block, tail := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" || !bytes.HasPrefix(rest, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil
		}
		rest = bytes.TrimSpace(tail)
		cert, err := x509.ParseCertificate(block.Bytes)
		if roots && (err != nil || (cert.SignatureAlgorithm != x509.SHA256WithRSA && cert.SignatureAlgorithm != x509.SHA1WithRSA)) {
			continue
		}
		if err != nil || cert.IsCA != (roots || len(certs) > 0) {
			return nil
		}
		if _, ok := cert.PublicKey.(*rsa.PublicKey); !ok {
			return nil
		}
		certs = append(certs, cert)
	}
	return certs
}

func certPEM(cert *x509.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
}

func (a *aliChannel) loadCertificates(keys map[string]string) error {
	app := alipayCertificates(keys["alipay_app_cert"], false)
	now := time.Now()
	if len(app) == 0 || now.Before(app[0].NotBefore) || now.After(app[0].NotAfter) {
		return errors.New("alipay_app_cert")
	}
	// Use the initialized SDK signer so raw Base64 and PEM private keys work alike.
	proof := []byte("payd application certificate check")
	sig, err := a.client.SignBytes(proof)

	if err != nil || app[0].CheckSignature(x509.SHA256WithRSA, proof, sig) != nil {
		return errors.New("alipay_app_cert_key")
	}
	platform := alipayCertificates(keys["alipay_platform_cert"], false)
	if len(platform) == 0 || bytes.Equal(app[0].RawSubjectPublicKeyInfo, platform[0].RawSubjectPublicKeyInfo) {
		return errors.New("alipay_platform_cert")
	}
	roots := alipayCertificates(keys["alipay_root_cert"], true)
	if len(roots) == 0 {
		return errors.New("alipay_root_cert")
	}
	opts := x509.VerifyOptions{Roots: x509.NewCertPool(), Intermediates: x509.NewCertPool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
	var bundle strings.Builder
	for _, cert := range roots {
		opts.Roots.AddCert(cert)
		bundle.WriteString(certPEM(cert))
	}
	for _, cert := range platform[1:] {
		opts.Intermediates.AddCert(cert)
	}
	if _, err := platform[0].Verify(opts); err != nil {
		return errors.New("alipay_cert_chain")
	}
	if err := a.client.LoadAppCertPublicKey(certPEM(app[0])); err != nil {
		return errors.New("alipay_app_cert")
	}
	if err := a.client.LoadAlipayCertPublicKey(certPEM(platform[0])); err != nil {
		return errors.New("alipay_platform_cert")
	}
	if err := a.client.LoadAliPayRootCert(bundle.String()); err != nil {
		return errors.New("alipay_root_cert")
	}
	// Match the SDK's certificate identifier. Signatures use RSA2.
	sn := md5.Sum([]byte(platform[0].Issuer.String() + platform[0].SerialNumber.String()))
	a.certSN = hex.EncodeToString(sn[:])
	return nil
}
