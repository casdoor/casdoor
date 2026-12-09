// Copyright 2026 The Casdoor Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package object

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"time"

	"github.com/cloudflare/circl/sign"
	"github.com/cloudflare/circl/sign/mldsa/mldsa44"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/golang-jwt/jwt/v5"
)

// ML-DSA (FIPS 204) tokens follow RFC 9964: kty "AKP", the public key in "pub", an empty context. The composite
// algorithms sign with ML-DSA and a traditional algorithm at once, a token stays valid only while both hold, per
// draft-ietf-jose-pq-composite-sigs and RFC 10073. Certificates and private keys use the OIDs of RFC 9881 and RFC 10073.

const mlDsaSeedSize = 32

type mlDsaParams struct {
	name          string
	oid           asn1.ObjectIdentifier
	scheme        sign.Scheme
	signatureSize int
	sign          func(sk sign.PrivateKey, msg []byte, ctx []byte) ([]byte, error)
}

type compositeParams struct {
	name  string
	oid   asn1.ObjectIdentifier
	mlDsa *mlDsaParams
	// trad is "P-256", "P-384" or "Ed25519"
	trad  string
	ph    crypto.Hash
	label string
}

var (
	mlDsa44 = &mlDsaParams{
		"ML-DSA-44",
		asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, 17},
		mldsa44.Scheme(), mldsa44.SignatureSize,
		func(sk sign.PrivateKey, msg []byte, ctx []byte) ([]byte, error) {
			sig := make([]byte, mldsa44.SignatureSize)
			return sig, mldsa44.SignTo(sk.(*mldsa44.PrivateKey), msg, ctx, true, sig)
		},
	}
	mlDsa65 = &mlDsaParams{
		"ML-DSA-65",
		asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, 18},
		mldsa65.Scheme(), mldsa65.SignatureSize,
		func(sk sign.PrivateKey, msg []byte, ctx []byte) ([]byte, error) {
			sig := make([]byte, mldsa65.SignatureSize)
			return sig, mldsa65.SignTo(sk.(*mldsa65.PrivateKey), msg, ctx, true, sig)
		},
	}
	mlDsa87 = &mlDsaParams{
		"ML-DSA-87",
		asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, 19},
		mldsa87.Scheme(), mldsa87.SignatureSize,
		func(sk sign.PrivateKey, msg []byte, ctx []byte) ([]byte, error) {
			sig := make([]byte, mldsa87.SignatureSize)
			return sig, mldsa87.SignTo(sk.(*mldsa87.PrivateKey), msg, ctx, true, sig)
		},
	}

	mlDsaAlgorithms = []*mlDsaParams{mlDsa44, mlDsa65, mlDsa87}

	compositeAlgorithms = []*compositeParams{
		{"ML-DSA-44-ES256", asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 6, 40}, mlDsa44, "P-256", crypto.SHA256, "COMPSIG-MLDSA44-ECDSA-P256-SHA256"},
		{"ML-DSA-65-ES256", asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 6, 45}, mlDsa65, "P-256", crypto.SHA512, "COMPSIG-MLDSA65-ECDSA-P256-SHA512"},
		{"ML-DSA-65-ES384", asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 6, 46}, mlDsa65, "P-384", crypto.SHA512, "COMPSIG-MLDSA65-ECDSA-P384-SHA512"},
		{"ML-DSA-87-ES384", asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 6, 49}, mlDsa87, "P-384", crypto.SHA512, "COMPSIG-MLDSA87-ECDSA-P384-SHA512"},
		{"ML-DSA-44-Ed25519", asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 6, 39}, mlDsa44, "Ed25519", crypto.SHA512, "COMPSIG-MLDSA44-Ed25519-SHA512"},
	}

	compositePrefix = []byte("CompositeAlgorithmSignatures2025")

	oidNamedCurveP256 = asn1.ObjectIdentifier{1, 2, 840, 10045, 3, 1, 7}
	oidNamedCurveP384 = asn1.ObjectIdentifier{1, 3, 132, 0, 34}
)

// PqcAlgorithms are the post-quantum signing algorithms of certs and tokens, ML-DSA and the composite ones
var PqcAlgorithms = func() []string {
	res := []string{}
	for _, p := range mlDsaAlgorithms {
		res = append(res, p.name)
	}
	for _, p := range compositeAlgorithms {
		res = append(res, p.name)
	}
	return res
}()

var pqcSigningMethods = map[string]*signingMethodPqc{}

func init() {
	for _, alg := range PqcAlgorithms {
		method := &signingMethodPqc{alg: alg}
		pqcSigningMethods[alg] = method
		jwt.RegisterSigningMethod(alg, func() jwt.SigningMethod {
			return method
		})
	}
}

func getMlDsaParams(alg string) *mlDsaParams {
	for _, p := range mlDsaAlgorithms {
		if p.name == alg {
			return p
		}
	}
	return nil
}

func getCompositeParams(alg string) *compositeParams {
	for _, p := range compositeAlgorithms {
		if p.name == alg {
			return p
		}
	}
	return nil
}

// IsPqcAlgorithm tells whether a token signing method or the crypto algorithm of a cert is ML-DSA or composite
func IsPqcAlgorithm(alg string) bool {
	return getMlDsaParams(alg) != nil || getCompositeParams(alg) != nil
}

// IsCompositeAlgorithm tells whether alg signs with ML-DSA and a traditional algorithm together
func IsCompositeAlgorithm(alg string) bool {
	return getCompositeParams(alg) != nil
}

func getPqcAlgorithmByOid(oid asn1.ObjectIdentifier) string {
	for _, p := range mlDsaAlgorithms {
		if p.oid.Equal(oid) {
			return p.name
		}
	}
	for _, p := range compositeAlgorithms {
		if p.oid.Equal(oid) {
			return p.name
		}
	}
	return ""
}

func getPqcOid(alg string) asn1.ObjectIdentifier {
	if p := getMlDsaParams(alg); p != nil {
		return p.oid
	}
	if p := getCompositeParams(alg); p != nil {
		return p.oid
	}
	return nil
}

// PqcPrivateKey is an ML-DSA private key, with the traditional private key of a composite algorithm
type PqcPrivateKey struct {
	Alg   string
	MlDsa sign.PrivateKey
	Seed  []byte
	Trad  crypto.Signer
}

// PqcPublicKey is an ML-DSA public key, with the traditional public key of a composite algorithm
type PqcPublicKey struct {
	Alg   string
	MlDsa sign.PublicKey
	Trad  crypto.PublicKey
}

func (k *PqcPrivateKey) Public() *PqcPublicKey {
	res := &PqcPublicKey{Alg: k.Alg, MlDsa: k.MlDsa.Public().(sign.PublicKey)}
	if k.Trad != nil {
		res.Trad = k.Trad.Public()
	}
	return res
}

type signingMethodPqc struct {
	alg string
}

func (m *signingMethodPqc) Alg() string {
	return m.alg
}

func (m *signingMethodPqc) Sign(signingString string, key interface{}) ([]byte, error) {
	privateKey, ok := key.(*PqcPrivateKey)
	if !ok || privateKey.Alg != m.alg {
		return nil, jwt.ErrInvalidKeyType
	}
	return pqcSign(privateKey, []byte(signingString))
}

func (m *signingMethodPqc) Verify(signingString string, signature []byte, key interface{}) error {
	publicKey, ok := key.(*PqcPublicKey)
	if !ok || publicKey.Alg != m.alg {
		return jwt.ErrInvalidKeyType
	}
	if !pqcVerify(publicKey, []byte(signingString), signature) {
		return jwt.ErrSignatureInvalid
	}
	return nil
}

func hashOf(h crypto.Hash, data []byte) []byte {
	var hasher hash.Hash
	switch h {
	case crypto.SHA384:
		hasher = sha512.New384()
	case crypto.SHA512:
		hasher = sha512.New()
	default:
		hasher = sha256.New()
	}
	hasher.Write(data)
	return hasher.Sum(nil)
}

// compositeMessage is M' of RFC 10073, with the empty context JOSE requires
func compositeMessage(p *compositeParams, msg []byte) []byte {
	res := append([]byte{}, compositePrefix...)
	res = append(res, p.label...)
	res = append(res, 0)
	return append(res, hashOf(p.ph, msg)...)
}

func tradHash(trad string) crypto.Hash {
	if trad == "P-384" {
		return crypto.SHA384
	}
	return crypto.SHA256
}

func pqcSign(key *PqcPrivateKey, msg []byte) ([]byte, error) {
	if p := getMlDsaParams(key.Alg); p != nil {
		return p.sign(key.MlDsa, msg, nil)
	}

	p := getCompositeParams(key.Alg)
	if p == nil || key.Trad == nil {
		return nil, fmt.Errorf("unsupported post-quantum algorithm: %s", key.Alg)
	}
	message := compositeMessage(p, msg)
	mlDsaSignature, err := p.mlDsa.sign(key.MlDsa, message, []byte(p.label))
	if err != nil {
		return nil, err
	}

	var tradSignature []byte
	switch tradKey := key.Trad.(type) {
	case *ecdsa.PrivateKey:
		tradSignature, err = ecdsa.SignASN1(rand.Reader, tradKey, hashOf(tradHash(p.trad), message))
	case ed25519.PrivateKey:
		tradSignature = ed25519.Sign(tradKey, message)
	default:
		err = errors.New("the composite key has no traditional private key")
	}
	if err != nil {
		return nil, err
	}
	return append(mlDsaSignature, tradSignature...), nil
}

func pqcVerify(key *PqcPublicKey, msg []byte, signature []byte) bool {
	if p := getMlDsaParams(key.Alg); p != nil {
		return len(signature) == p.signatureSize && p.scheme.Verify(key.MlDsa, msg, signature, nil)
	}

	p := getCompositeParams(key.Alg)
	if p == nil || len(signature) <= p.mlDsa.signatureSize {
		return false
	}
	message := compositeMessage(p, msg)
	mlDsaSignature, tradSignature := signature[:p.mlDsa.signatureSize], signature[p.mlDsa.signatureSize:]
	if !p.mlDsa.scheme.Verify(key.MlDsa, message, mlDsaSignature, &sign.SignatureOpts{Context: p.label}) {
		return false
	}

	switch tradKey := key.Trad.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(tradKey, hashOf(tradHash(p.trad), message), tradSignature)
	case ed25519.PublicKey:
		return len(tradSignature) == ed25519.SignatureSize && ed25519.Verify(tradKey, message, tradSignature)
	}
	return false
}

func generatePqcPrivateKey(alg string) (*PqcPrivateKey, error) {
	params := getMlDsaParams(alg)
	composite := getCompositeParams(alg)
	if composite != nil {
		params = composite.mlDsa
	}
	if params == nil {
		return nil, fmt.Errorf("unsupported post-quantum algorithm: %s", alg)
	}

	seed := make([]byte, mlDsaSeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	_, mlDsaKey := params.scheme.DeriveKey(seed)
	res := &PqcPrivateKey{Alg: alg, MlDsa: mlDsaKey, Seed: seed}
	if composite == nil {
		return res, nil
	}

	var err error
	switch composite.trad {
	case "P-256":
		res.Trad, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "P-384":
		res.Trad, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	case "Ed25519":
		_, res.Trad, err = ed25519.GenerateKey(rand.Reader)
	}
	return res, err
}

// marshalPublicKey is the public key of RFC 9964 and RFC 10073: the ML-DSA public key, then the traditional one
// as an uncompressed point or 32 bytes of Ed25519
func (k *PqcPublicKey) marshal() ([]byte, error) {
	res, err := k.MlDsa.MarshalBinary()
	if err != nil {
		return nil, err
	}
	switch tradKey := k.Trad.(type) {
	case nil:
	case *ecdsa.PublicKey:
		point, err := tradKey.Bytes()
		if err != nil {
			return nil, err
		}
		res = append(res, point...)
	case ed25519.PublicKey:
		res = append(res, tradKey...)
	default:
		return nil, errors.New("unsupported traditional public key")
	}
	return res, nil
}

func unmarshalPqcPublicKey(alg string, data []byte) (*PqcPublicKey, error) {
	params := getMlDsaParams(alg)
	composite := getCompositeParams(alg)
	if composite != nil {
		params = composite.mlDsa
	}
	if params == nil {
		return nil, fmt.Errorf("unsupported post-quantum algorithm: %s", alg)
	}

	size := params.scheme.PublicKeySize()
	if len(data) < size || (composite == nil && len(data) != size) {
		return nil, fmt.Errorf("the %s public key has a wrong length", alg)
	}
	mlDsaKey, err := params.scheme.UnmarshalBinaryPublicKey(data[:size])
	if err != nil {
		return nil, err
	}
	res := &PqcPublicKey{Alg: alg, MlDsa: mlDsaKey}
	if composite == nil {
		return res, nil
	}

	tradData := data[size:]
	switch composite.trad {
	case "P-256":
		res.Trad, err = ecdsa.ParseUncompressedPublicKey(elliptic.P256(), tradData)
	case "P-384":
		res.Trad, err = ecdsa.ParseUncompressedPublicKey(elliptic.P384(), tradData)
	case "Ed25519":
		if len(tradData) != ed25519.PublicKeySize {
			return nil, errors.New("the Ed25519 public key has a wrong length")
		}
		res.Trad = ed25519.PublicKey(tradData)
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

type ecPrivateKeyWithoutPublic struct {
	Version       int
	PrivateKey    []byte
	NamedCurveOID asn1.ObjectIdentifier `asn1:"optional,explicit,tag:0"`
}

// marshalPrivateKey is the private key of RFC 9964 and RFC 10073: the 32-byte ML-DSA seed, then the RFC 5915
// ECPrivateKey without its public key or the 32-byte Ed25519 seed
func (k *PqcPrivateKey) marshal() ([]byte, error) {
	res := append([]byte{}, k.Seed...)
	switch tradKey := k.Trad.(type) {
	case nil:
	case *ecdsa.PrivateKey:
		curveOid := oidNamedCurveP256
		if tradKey.Curve == elliptic.P384() {
			curveOid = oidNamedCurveP384
		}
		scalar, err := tradKey.Bytes()
		if err != nil {
			return nil, err
		}
		der, err := asn1.Marshal(ecPrivateKeyWithoutPublic{Version: 1, PrivateKey: scalar, NamedCurveOID: curveOid})
		if err != nil {
			return nil, err
		}
		res = append(res, der...)
	case ed25519.PrivateKey:
		res = append(res, tradKey.Seed()...)
	default:
		return nil, errors.New("unsupported traditional private key")
	}
	return res, nil
}

func unmarshalPqcPrivateKey(alg string, data []byte) (*PqcPrivateKey, error) {
	params := getMlDsaParams(alg)
	composite := getCompositeParams(alg)
	if composite != nil {
		params = composite.mlDsa
	}
	if params == nil {
		return nil, fmt.Errorf("unsupported post-quantum algorithm: %s", alg)
	}
	if len(data) < mlDsaSeedSize || (composite == nil && len(data) != mlDsaSeedSize) {
		return nil, fmt.Errorf("the %s private key has a wrong length", alg)
	}

	seed := append([]byte{}, data[:mlDsaSeedSize]...)
	_, mlDsaKey := params.scheme.DeriveKey(seed)
	res := &PqcPrivateKey{Alg: alg, MlDsa: mlDsaKey, Seed: seed}
	if composite == nil {
		return res, nil
	}

	tradData := data[mlDsaSeedSize:]
	if composite.trad == "Ed25519" {
		if len(tradData) != ed25519.SeedSize {
			return nil, errors.New("the Ed25519 private key has a wrong length")
		}
		res.Trad = ed25519.NewKeyFromSeed(tradData)
		return res, nil
	}

	ecKey, err := x509.ParseECPrivateKey(tradData)
	if err != nil {
		return nil, err
	}
	if (composite.trad == "P-256") != (ecKey.Curve == elliptic.P256()) {
		return nil, errors.New("the ECDSA private key is on a wrong curve")
	}
	res.Trad = ecKey
	return res, nil
}

type pqcAlgorithmIdentifier struct {
	Algorithm asn1.ObjectIdentifier
}

type pqcSubjectPublicKeyInfo struct {
	Algorithm pqcAlgorithmIdentifier
	PublicKey asn1.BitString
}

type pqcOneAsymmetricKey struct {
	Version    int
	Algorithm  pqcAlgorithmIdentifier
	PrivateKey []byte
	Attributes asn1.RawValue  `asn1:"optional,tag:0"`
	PublicKey  asn1.BitString `asn1:"optional,tag:1"`
}

type pqcCertificate struct {
	TbsCertificate     asn1.RawValue
	SignatureAlgorithm pqcAlgorithmIdentifier
	Signature          asn1.BitString
}

type pqcValidity struct {
	NotBefore asn1.RawValue
	NotAfter  asn1.RawValue
}

type pqcTbsCertificate struct {
	Version            int `asn1:"explicit,tag:0"`
	SerialNumber       *big.Int
	SignatureAlgorithm pqcAlgorithmIdentifier
	Issuer             asn1.RawValue
	Validity           pqcValidity
	Subject            asn1.RawValue
	PublicKey          pqcSubjectPublicKeyInfo
	Extensions         []pkix.Extension `asn1:"explicit,tag:3"`
}

// marshalCertificateTime is UTCTime before 2050 and GeneralizedTime from then on, as RFC 5280 requires
func marshalCertificateTime(t time.Time) (asn1.RawValue, error) {
	params := "utc"
	if t.UTC().Year() >= 2050 {
		params = "generalized"
	}
	der, err := asn1.MarshalWithParams(t.UTC().Truncate(time.Second), params)
	if err != nil {
		return asn1.RawValue{}, err
	}
	return asn1.RawValue{FullBytes: der}, nil
}

func marshalPqcPublicKeyInfo(key *PqcPublicKey) ([]byte, error) {
	publicKey, err := key.marshal()
	if err != nil {
		return nil, err
	}
	return asn1.Marshal(pqcSubjectPublicKeyInfo{
		Algorithm: pqcAlgorithmIdentifier{Algorithm: getPqcOid(key.Alg)},
		PublicKey: asn1.BitString{Bytes: publicKey, BitLength: 8 * len(publicKey)},
	})
}

func marshalPqcPrivateKey(key *PqcPrivateKey) ([]byte, error) {
	privateKey, err := key.marshal()
	if err != nil {
		return nil, err
	}
	if !IsCompositeAlgorithm(key.Alg) {
		// the seed form of the ML-DSA-PrivateKey CHOICE of RFC 9881, [0] IMPLICIT OCTET STRING
		privateKey = append([]byte{0x80, byte(len(privateKey))}, privateKey...)
	}
	return asn1.Marshal(pqcOneAsymmetricKey{
		Version:    0,
		Algorithm:  pqcAlgorithmIdentifier{Algorithm: getPqcOid(key.Alg)},
		PrivateKey: privateKey,
	})
}

// generatePqcKeys creates an ML-DSA or composite key pair and a self-signed certificate, both in PEM
func generatePqcKeys(alg string, expireInYears int, commonName string, organization string) (string, string, error) {
	key, err := generatePqcPrivateKey(alg)
	if err != nil {
		return "", "", err
	}

	name, err := asn1.Marshal(pkix.Name{CommonName: commonName, Organization: []string{organization}}.ToRDNSequence())
	if err != nil {
		return "", "", err
	}
	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", err
	}
	notBefore, err := marshalCertificateTime(time.Now().Add(-time.Minute))
	if err != nil {
		return "", "", err
	}
	notAfter, err := marshalCertificateTime(time.Now().AddDate(expireInYears, 0, 0))
	if err != nil {
		return "", "", err
	}

	publicKey, err := key.Public().marshal()
	if err != nil {
		return "", "", err
	}
	basicConstraints, err := asn1.Marshal(struct {
		IsCA bool `asn1:"optional"`
	}{IsCA: true})
	if err != nil {
		return "", "", err
	}
	// digitalSignature and keyCertSign
	keyUsage, err := asn1.Marshal(asn1.BitString{Bytes: []byte{0x84}, BitLength: 6})
	if err != nil {
		return "", "", err
	}

	algorithm := pqcAlgorithmIdentifier{Algorithm: getPqcOid(alg)}
	tbsDer, err := asn1.Marshal(pqcTbsCertificate{
		Version:            2,
		SerialNumber:       serialNumber,
		SignatureAlgorithm: algorithm,
		Issuer:             asn1.RawValue{FullBytes: name},
		Validity:           pqcValidity{NotBefore: notBefore, NotAfter: notAfter},
		Subject:            asn1.RawValue{FullBytes: name},
		PublicKey: pqcSubjectPublicKeyInfo{
			Algorithm: algorithm,
			PublicKey: asn1.BitString{Bytes: publicKey, BitLength: 8 * len(publicKey)},
		},
		Extensions: []pkix.Extension{
			{Id: asn1.ObjectIdentifier{2, 5, 29, 15}, Critical: true, Value: keyUsage},
			{Id: asn1.ObjectIdentifier{2, 5, 29, 19}, Critical: true, Value: basicConstraints},
		},
	})
	if err != nil {
		return "", "", err
	}

	signature, err := pqcSign(key, tbsDer)
	if err != nil {
		return "", "", err
	}
	certDer, err := asn1.Marshal(pqcCertificate{
		TbsCertificate:     asn1.RawValue{FullBytes: tbsDer},
		SignatureAlgorithm: algorithm,
		Signature:          asn1.BitString{Bytes: signature, BitLength: 8 * len(signature)},
	})
	if err != nil {
		return "", "", err
	}

	keyDer, err := marshalPqcPrivateKey(key)
	if err != nil {
		return "", "", err
	}

	certPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDer})
	keyPem := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDer})
	return string(certPem), string(keyPem), nil
}

// ParsePqcPrivateKey reads an ML-DSA or composite private key in PKCS #8 PEM, the ML-DSA key as the seed, the
// expanded key or both
func ParsePqcPrivateKey(privateKeyPem string) (*PqcPrivateKey, error) {
	block, _ := pem.Decode([]byte(privateKeyPem))
	if block == nil {
		return nil, errors.New("the post-quantum private key is not in PEM")
	}

	var info pqcOneAsymmetricKey
	rest, err := asn1.Unmarshal(block.Bytes, &info)
	if err != nil {
		return nil, err
	}
	if len(rest) != 0 {
		return nil, errors.New("trailing data after the post-quantum private key")
	}

	alg := getPqcAlgorithmByOid(info.Algorithm.Algorithm)
	if alg == "" {
		return nil, errors.New("the private key is not an ML-DSA or composite key")
	}
	if IsCompositeAlgorithm(alg) {
		return unmarshalPqcPrivateKey(alg, info.PrivateKey)
	}

	var choice asn1.RawValue
	if _, err = asn1.Unmarshal(info.PrivateKey, &choice); err != nil {
		return nil, err
	}
	switch {
	case choice.Class == asn1.ClassContextSpecific && choice.Tag == 0:
		return unmarshalPqcPrivateKey(alg, choice.Bytes)
	case choice.Class == asn1.ClassUniversal && choice.Tag == asn1.TagSequence:
		var both struct {
			Seed        []byte
			ExpandedKey []byte
		}
		if _, err = asn1.Unmarshal(info.PrivateKey, &both); err != nil {
			return nil, err
		}
		return unmarshalPqcPrivateKey(alg, both.Seed)
	case choice.Class == asn1.ClassUniversal && choice.Tag == asn1.TagOctetString:
		// the expanded key alone, which cannot be stored as a seed again
		mlDsaKey, err := getMlDsaParams(alg).scheme.UnmarshalBinaryPrivateKey(choice.Bytes)
		if err != nil {
			return nil, err
		}
		return &PqcPrivateKey{Alg: alg, MlDsa: mlDsaKey}, nil
	}
	return nil, errors.New("unsupported ML-DSA private key format")
}

// ParsePqcPublicKey reads the ML-DSA or composite public key of a certificate or a PUBLIC KEY in PEM
func ParsePqcPublicKey(certificatePem string) (*PqcPublicKey, error) {
	block, _ := pem.Decode([]byte(certificatePem))
	if block == nil {
		return nil, errors.New("the post-quantum certificate is not in PEM")
	}

	spkiDer := block.Bytes
	if block.Type == "CERTIFICATE" {
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		spkiDer = certificate.RawSubjectPublicKeyInfo
	}

	var info pqcSubjectPublicKeyInfo
	if rest, err := asn1.Unmarshal(spkiDer, &info); err != nil {
		return nil, err
	} else if len(rest) != 0 {
		return nil, errors.New("trailing data after the post-quantum public key")
	}
	alg := getPqcAlgorithmByOid(info.Algorithm.Algorithm)
	if alg == "" {
		return nil, errors.New("the public key is not an ML-DSA or composite key")
	}
	return unmarshalPqcPublicKey(alg, info.PublicKey.RightAlign())
}

// verifyPqcCertificate checks the self-signature of an ML-DSA or composite certificate
func verifyPqcCertificate(certificatePem string) error {
	block, _ := pem.Decode([]byte(certificatePem))
	if block == nil || block.Type != "CERTIFICATE" {
		return errors.New("the post-quantum certificate is not in PEM")
	}
	var certificate pqcCertificate
	if _, err := asn1.Unmarshal(block.Bytes, &certificate); err != nil {
		return err
	}
	publicKey, err := ParsePqcPublicKey(certificatePem)
	if err != nil {
		return err
	}
	if !getPqcOid(publicKey.Alg).Equal(certificate.SignatureAlgorithm.Algorithm) {
		return errors.New("the certificate is not self-signed with its own key")
	}
	if !pqcVerify(publicKey, certificate.TbsCertificate.FullBytes, certificate.Signature.RightAlign()) {
		return errors.New("the certificate signature is invalid")
	}
	return nil
}

// GetPqcJsonWebKey returns the JWK of an ML-DSA or composite certificate, kty "AKP" with the public key in "pub"
func GetPqcJsonWebKey(certificatePem string, keyId string) (map[string]interface{}, error) {
	publicKey, err := ParsePqcPublicKey(certificatePem)
	if err != nil {
		return nil, err
	}
	pub, err := publicKey.marshal()
	if err != nil {
		return nil, err
	}

	res := map[string]interface{}{
		"kty": "AKP",
		"alg": publicKey.Alg,
		"pub": base64.RawURLEncoding.EncodeToString(pub),
		"kid": keyId,
		"use": "sig",
	}
	if block, _ := pem.Decode([]byte(certificatePem)); block != nil && block.Type == "CERTIFICATE" {
		res["x5c"] = []string{base64.StdEncoding.EncodeToString(block.Bytes)}
	}
	return res, nil
}

// getPqcOidcHash is the hash of at_hash and c_hash: the pre-hash of a composite algorithm, SHA-256, SHA-384 or
// SHA-512 by the security category of ML-DSA
func getPqcOidcHash(alg string) hash.Hash {
	if p := getCompositeParams(alg); p != nil {
		if p.ph == crypto.SHA512 {
			return sha512.New()
		}
		return sha256.New()
	}
	switch alg {
	case "ML-DSA-65":
		return sha512.New384()
	case "ML-DSA-87":
		return sha512.New()
	}
	return sha256.New()
}

func isPqcCertificate(certificatePem string) bool {
	_, err := ParsePqcPublicKey(certificatePem)
	return err == nil
}

// pqcCertificateMatchesKey tells whether the private key of a cert belongs to its certificate
func pqcCertificateMatchesKey(certificatePem string, privateKeyPem string) bool {
	publicKey, err := ParsePqcPublicKey(certificatePem)
	if err != nil {
		return false
	}
	privateKey, err := ParsePqcPrivateKey(privateKeyPem)
	if err != nil {
		return false
	}
	a, err := publicKey.marshal()
	if err != nil {
		return false
	}
	b, err := privateKey.Public().marshal()
	if err != nil {
		return false
	}
	return bytes.Equal(a, b)
}
