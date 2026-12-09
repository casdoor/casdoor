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
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"sort"
	"strings"
	"time"

	"github.com/casdoor/casdoor/ee/gm"
	"github.com/casdoor/casdoor/util"
)

// CryptoAsset is one use of a cryptographic algorithm in an organization: a signing key, how an application signs its
// tokens, how passwords are hashed, a TLS certificate
type CryptoAsset struct {
	Category   string `json:"category"`
	Object     string `json:"object"`
	Owner      string `json:"owner"`
	Name       string `json:"name"`
	Usage      string `json:"usage"`
	Algorithm  string `json:"algorithm"`
	KeySize    int    `json:"keySize"`
	Count      int    `json:"count"`
	ExpireTime string `json:"expireTime"`
	// QuantumSafe is "Yes", "Hybrid", "Symmetric" or "No"
	QuantumSafe string `json:"quantumSafe"`
	// Risk is "High", "Medium", "Low" or "None"
	Risk string `json:"risk"`
	// Issue is what is wrong, a key the console translates
	Issue string `json:"issue"`
	// Cnsa2 tells whether the algorithm is allowed by CNSA 2.0 once its transition ends
	Cnsa2 bool `json:"cnsa2"`
	// Migratable is a token signing key that can be moved to another algorithm
	Migratable bool `json:"migratable"`
	// PolicyViolation is a signing algorithm that the crypto policy of the organization doesn't allow
	PolicyViolation bool `json:"policyViolation"`
}

type CryptoInventory struct {
	Assets          []*CryptoAsset `json:"assets"`
	High            int            `json:"high"`
	Medium          int            `json:"medium"`
	Low             int            `json:"low"`
	SigningKeys     int            `json:"signingKeys"`
	QuantumSafeKeys int            `json:"quantumSafeKeys"`
	CryptoPolicy    string         `json:"cryptoPolicy"`
}

var riskOrder = map[string]int{"High": 0, "Medium": 1, "Low": 2, "None": 3}

// classifySigningAlgorithm says how an algorithm of JWS holds up against a quantum computer and today
func classifySigningAlgorithm(alg string, keySize int) (quantumSafe string, risk string, issue string, cnsa2 bool) {
	switch {
	case getMlDsaParams(alg) != nil:
		return "Yes", "None", "", alg == "ML-DSA-87"
	case getCompositeParams(alg) != nil:
		return "Hybrid", "None", "", alg == "ML-DSA-87-ES384"
	case strings.HasPrefix(alg, "HS"):
		return "Symmetric", "None", "", alg == "HS384" || alg == "HS512"
	case strings.HasPrefix(alg, "RS") || strings.HasPrefix(alg, "PS") || alg == "RSA":
		if keySize > 0 && keySize < 2048 {
			return "No", "High", "rsa-too-short", false
		}
		if keySize > 0 && keySize < 3072 {
			return "No", "Medium", "quantum-vulnerable", false
		}
		return "No", "Low", "quantum-vulnerable", false
	case alg == "ES256" || alg == "EdDSA":
		return "No", "Medium", "quantum-vulnerable-256", false
	case alg == gm.Alg:
		return "No", "Medium", "quantum-vulnerable-sm2", false
	case alg == "ES384" || alg == "ES512" || alg == "ECC":
		return "No", "Low", "quantum-vulnerable", false
	}
	return "No", "Medium", "unknown-algorithm", false
}

// getCertificateKey reads the algorithm family and key size from the certificate itself, an imported certificate
// may not be what CryptoAlgorithm says
func getCertificateKey(certificate string) (string, int) {
	if publicKey, err := ParsePqcPublicKey(certificate); err == nil {
		return publicKey.Alg, 0
	}
	if gm.IsSm2Certificate(certificate) {
		return gm.Alg, 256
	}
	block, _ := pem.Decode([]byte(certificate))
	if block == nil {
		return "", 0
	}
	var key any
	if block.Type == "CERTIFICATE" {
		x509Cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return "", 0
		}
		key = x509Cert.PublicKey
	} else if parsed, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		key = parsed
	}
	switch k := key.(type) {
	case *rsa.PublicKey:
		return "RSA", k.N.BitLen()
	case *ecdsa.PublicKey:
		return "ECDSA", k.Curve.Params().BitSize
	case ed25519.PublicKey:
		return "EdDSA", 256
	}
	return "", 0
}

func newCertCryptoAsset(cert *Cert) *CryptoAsset {
	asset := &CryptoAsset{
		Category:   "Signing key",
		Object:     "cert",
		Owner:      cert.Owner,
		Name:       cert.Name,
		Usage:      cert.Scope,
		Algorithm:  cert.CryptoAlgorithm,
		KeySize:    cert.BitSize,
		ExpireTime: cert.ExpireTime,
	}
	if cert.Type == "SSL" {
		asset.Category = "TLS certificate"
	}

	family, keySize := getCertificateKey(cert.Certificate)
	if IsPqcAlgorithm(family) {
		asset.Algorithm = family
	}
	if keySize > 0 {
		asset.KeySize = keySize
	}
	if family == "ECDSA" && cert.Type == "x509" {
		switch keySize {
		case 256:
			asset.Algorithm = "ES256"
		case 384:
			asset.Algorithm = "ES384"
		case 521:
			asset.Algorithm = "ES512"
		}
	}
	if family == "EdDSA" {
		asset.Algorithm = "EdDSA"
	}
	if cert.Certificate != "" {
		if expireTime, err := util.GetCertExpireTime(cert.Certificate); err == nil {
			asset.ExpireTime = expireTime
		}
	}

	asset.QuantumSafe, asset.Risk, asset.Issue, asset.Cnsa2 = classifySigningAlgorithm(asset.Algorithm, asset.KeySize)
	if cert.Type == "SSL" {
		// a TLS certificate only proves who the server is while the handshake runs, what a quantum computer recorded
		// earlier is protected by the key exchange instead
		if asset.QuantumSafe == "No" {
			asset.Risk, asset.Issue = "Low", "tls-certificate"
		}
		if family == "ECDSA" && keySize == 256 {
			asset.Algorithm = "ECDSA P-256"
		}
	}
	if t, err := time.Parse(time.RFC3339, asset.ExpireTime); err == nil && t.Before(time.Now()) {
		asset.Risk, asset.Issue = "High", "expired"
	}
	asset.Migratable = cert.Type == "x509" && cert.PrivateKey != "" && !cert.IsHsmKey() && !IsPqcAlgorithm(asset.Algorithm)
	return asset
}

// getPasswordHashRisk is how a password hash holds up when the database leaks
func getPasswordHashRisk(passwordType string) (string, string) {
	switch passwordType {
	case "", "plain":
		return "High", "plain-password"
	case "md5-salt", "salt", "sha512-salt":
		return "Medium", "fast-hash"
	}
	return "None", ""
}

type passwordTypeCount struct {
	PasswordType string
	Count        int
}

// GetCryptoInventory lists the algorithms an organization relies on, the riskiest first
func GetCryptoInventory(owner string) (*CryptoInventory, error) {
	organization, err := getOrganization("admin", owner)
	if err != nil {
		return nil, err
	}
	if organization == nil {
		return nil, nil
	}

	res := &CryptoInventory{Assets: []*CryptoAsset{}}

	certs := []*Cert{}
	if err = ormer.Engine.Where("owner = ?", owner).Find(&certs); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, cert := range certs {
		seen[cert.GetId()] = true
		res.Assets = append(res.Assets, newCertCryptoAsset(cert))
	}

	applications := []*Application{}
	if err = ormer.Engine.Where("organization = ?", owner).Find(&applications); err != nil {
		return nil, err
	}
	for _, application := range applications {
		method := application.TokenSigningMethod
		if method == "" {
			method = "RS256"
		}

		asset := &CryptoAsset{
			Category:  "Token signing",
			Object:    "application",
			Owner:     application.Owner,
			Name:      application.Name,
			Usage:     application.Cert,
			Algorithm: method,
		}
		var cert *Cert
		if !strings.HasPrefix(method, "HS") {
			cert, err = GetCertByApplication(application)
			if err != nil {
				return nil, err
			}
		}
		if cert != nil {
			asset.Usage = cert.Name
			certAsset := newCertCryptoAsset(cert)
			asset.KeySize = certAsset.KeySize
			// the cert of another organization, such as cert-built-in, is listed too
			if !seen[cert.GetId()] {
				seen[cert.GetId()] = true
				res.Assets = append(res.Assets, certAsset)
			}
		}
		asset.QuantumSafe, asset.Risk, asset.Issue, asset.Cnsa2 = classifySigningAlgorithm(method, asset.KeySize)
		if cert != nil && !isSigningMethodOfCert(method, cert) {
			asset.Risk, asset.Issue = "High", "method-mismatch"
		}
		res.Assets = append(res.Assets, asset)
	}

	counts := []passwordTypeCount{}
	err = ormer.Engine.Table(&User{}).Select("password_type, count(*) as count").
		Where("owner = ? and password != ''", owner).GroupBy("password_type").Find(&counts)
	if err != nil {
		return nil, err
	}
	hasOrganizationType := false
	for _, count := range counts {
		passwordType := count.PasswordType
		if passwordType == "" {
			passwordType = "plain"
		}
		risk, issue := getPasswordHashRisk(passwordType)
		res.Assets = append(res.Assets, &CryptoAsset{
			Category:    "Password hashing",
			Object:      "user",
			Owner:       owner,
			Name:        passwordType,
			Usage:       organization.PasswordType,
			Algorithm:   passwordType,
			Count:       count.Count,
			QuantumSafe: "Symmetric",
			Risk:        risk,
			Issue:       issue,
		})
		hasOrganizationType = hasOrganizationType || passwordType == organization.PasswordType
	}
	if !hasOrganizationType {
		risk, issue := getPasswordHashRisk(organization.PasswordType)
		res.Assets = append(res.Assets, &CryptoAsset{
			Category:    "Password hashing",
			Object:      "organization",
			Owner:       "admin",
			Name:        organization.Name,
			Usage:       organization.PasswordType,
			Algorithm:   organization.PasswordType,
			QuantumSafe: "Symmetric",
			Risk:        risk,
			Issue:       issue,
		})
	}

	if CheckCryptoAssetPolicyHook != nil {
		for _, asset := range res.Assets {
			if asset.Category != "Signing key" && asset.Category != "Token signing" {
				continue
			}
			var allowed bool
			res.CryptoPolicy, allowed = CheckCryptoAssetPolicyHook(owner, asset.Algorithm, asset.KeySize)
			asset.PolicyViolation = !allowed
		}
	}

	sort.SliceStable(res.Assets, func(i, j int) bool {
		return riskOrder[res.Assets[i].Risk] < riskOrder[res.Assets[j].Risk]
	})
	for _, asset := range res.Assets {
		switch asset.Risk {
		case "High":
			res.High++
		case "Medium":
			res.Medium++
		case "Low":
			res.Low++
		}
		if asset.Category == "Signing key" {
			res.SigningKeys++
			if asset.QuantumSafe == "Yes" || asset.QuantumSafe == "Hybrid" {
				res.QuantumSafeKeys++
			}
		}
	}
	return res, nil
}

// isSigningMethodOfCert tells whether the key of a cert can sign tokens with a JWS algorithm
func isSigningMethodOfCert(method string, cert *Cert) bool {
	if cert.Certificate == "" {
		return true
	}
	family, _ := getCertificateKey(cert.Certificate)
	switch {
	case IsPqcAlgorithm(method):
		return family == method
	case strings.HasPrefix(method, "RS") || strings.HasPrefix(method, "PS"):
		return family == "RSA"
	case strings.HasPrefix(method, "ES"):
		return family == "ECDSA"
	case method == gm.Alg:
		return family == gm.Alg
	}
	return family == "" || IsPqcAlgorithm(family) == IsPqcAlgorithm(method)
}
