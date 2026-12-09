// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"fmt"
	"strings"

	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

const (
	// CryptoPolicyCnsa2Transition allows the CNSA 2.0 algorithms and the CNSA 1.0 ones NSA still accepts until the
	// transition ends: RSA of 3072 bits or more and ECDSA P-384
	CryptoPolicyCnsa2Transition = "CNSA 2.0 transition"
	// CryptoPolicyCnsa2 allows only ML-DSA-87, alone or with ECDSA P-384
	CryptoPolicyCnsa2 = "CNSA 2.0"

	cnsa2PreferredAlgorithm = "ML-DSA-87"
)

var CryptoPolicies = []string{"", CryptoPolicyCnsa2Transition, CryptoPolicyCnsa2}

// isAllowedByCryptoPolicy tells whether a JWS algorithm with a key of keySize bits meets a crypto policy
func isAllowedByCryptoPolicy(policy string, alg string, keySize int) bool {
	switch policy {
	case "":
		return true
	case CryptoPolicyCnsa2:
		return util.InSlice([]string{"ML-DSA-87", "ML-DSA-87-ES384", "HS384", "HS512"}, alg)
	case CryptoPolicyCnsa2Transition:
		if util.InSlice([]string{"ML-DSA-87", "ML-DSA-87-ES384", "HS384", "HS512", "ES384"}, alg) {
			return true
		}
		isRsa := strings.HasPrefix(alg, "RS") || strings.HasPrefix(alg, "PS")
		// the CNSA 1.0 RSA keys are 3072 bits or more, with SHA-384 at least
		return isRsa && keySize >= 3072 && !strings.HasSuffix(alg, "256")
	}
	return false
}

func getCryptoPolicyOfOwner(owner string) string {
	if owner == "admin" {
		owner = "built-in"
	}
	policy := GetCachedEnterprisePolicy(owner)
	if policy == nil {
		return ""
	}
	return policy.CryptoPolicy
}

func getCryptoPolicyAlgorithms(policy string) string {
	if policy == CryptoPolicyCnsa2 {
		return "ML-DSA-87, ML-DSA-87-ES384, HS384, HS512"
	}
	return "ML-DSA-87, ML-DSA-87-ES384, ES384, RS384, RS512, PS384, PS512 (3072 bits or more), HS384, HS512"
}

// applyCertCryptoPolicy refuses the signing keys the crypto policy of the cert's organization doesn't allow. A new
// cert that has no key yet is switched to ML-DSA-87, so that adding a cert in the console keeps working.
func applyCertCryptoPolicy(cert *object.Cert, isNew bool, lang string) error {
	if cert == nil || cert.Type != "x509" {
		return nil
	}
	policy := getCryptoPolicyOfOwner(cert.Owner)
	if policy == "" || isAllowedByCryptoPolicy(policy, cert.CryptoAlgorithm, cert.BitSize) {
		return nil
	}
	if isNew && cert.Certificate == "" && !cert.IsHsmKey() {
		cert.CryptoAlgorithm = cnsa2PreferredAlgorithm
		cert.BitSize = 0
		return nil
	}
	return fmt.Errorf(i18n.Translate(lang, "enterprise:The crypto policy %s of the organization does not allow %s, use one of: %s"),
		policy, getAlgorithmWithKeySize(cert.CryptoAlgorithm, cert.BitSize), getCryptoPolicyAlgorithms(policy))
}

func getAlgorithmWithKeySize(alg string, keySize int) string {
	if (strings.HasPrefix(alg, "RS") || strings.HasPrefix(alg, "PS")) && keySize > 0 {
		return fmt.Sprintf("%s (%d bits)", alg, keySize)
	}
	return alg
}

// checkApplicationCryptoPolicy refuses a token signing method, or a cert, that the crypto policy of the
// application's organization doesn't allow
func checkApplicationCryptoPolicy(application *object.Application, lang string) error {
	if application == nil {
		return nil
	}
	policy := getCryptoPolicyOfOwner(application.Organization)
	if policy == "" {
		return nil
	}

	method := application.TokenSigningMethod
	if method == "" {
		method = "RS256"
	}
	keySize := 0
	if !strings.HasPrefix(method, "HS") {
		cert, err := object.GetCertByApplication(application)
		if err != nil {
			return err
		}
		if cert != nil {
			keySize = cert.BitSize
		}
	}
	if isAllowedByCryptoPolicy(policy, method, keySize) {
		return nil
	}
	return fmt.Errorf(i18n.Translate(lang, "enterprise:The crypto policy %s of the organization does not allow %s, use one of: %s"),
		policy, getAlgorithmWithKeySize(method, keySize), getCryptoPolicyAlgorithms(policy))
}

// checkCryptoAssetPolicy tells the crypto policy of an organization and whether it allows an algorithm, for the
// crypto inventory
func checkCryptoAssetPolicy(owner string, alg string, keySize int) (string, bool) {
	policy := getCryptoPolicyOfOwner(owner)
	return policy, isAllowedByCryptoPolicy(policy, alg, keySize)
}
