// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"fmt"
	"strings"
	"time"

	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

// CertMigrationApplication is an application whose tokens a cert migration moves to the new algorithm
type CertMigrationApplication struct {
	Owner        string `json:"owner"`
	Name         string `json:"name"`
	Organization string `json:"organization"`
	FromMethod   string `json:"fromMethod"`
	ToMethod     string `json:"toMethod"`
}

// CertMigration is what moving a token signing cert to another algorithm does, planned or done
type CertMigration struct {
	Cert          string                      `json:"cert"`
	FromAlgorithm string                      `json:"fromAlgorithm"`
	ToAlgorithm   string                      `json:"toAlgorithm"`
	KeyId         string                      `json:"keyId"`
	PreviousKeyId string                      `json:"previousKeyId"`
	Applications  []*CertMigrationApplication `json:"applications"`
	Applied       bool                        `json:"applied"`
}

var migrationTargets = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512"}

func isMigrationTarget(alg string) bool {
	return object.IsPqcAlgorithm(alg) || util.InSlice(migrationTargets, alg)
}

// getApplicationsSignedByCert lists the applications whose tokens a cert signs: those naming it, and for
// cert-built-in those naming no cert
func getApplicationsSignedByCert(cert *object.Cert) ([]*object.Application, error) {
	applications := []*object.Application{}
	session := object.GetOrmer().Engine.Where("cert = ?", cert.Name)
	if cert.Owner == "admin" && cert.Name == "cert-built-in" {
		session = object.GetOrmer().Engine.Where("cert = ? or cert = ''", cert.Name)
	}
	if cert.Owner != "admin" {
		session = session.And("organization = ?", cert.Owner)
	}
	if err := session.Find(&applications); err != nil {
		return nil, err
	}

	res := []*object.Application{}
	for _, application := range applications {
		if strings.HasPrefix(application.TokenSigningMethod, "HS") {
			continue
		}
		signingCert, err := object.GetCertByApplication(application)
		if err != nil {
			return nil, err
		}
		if signingCert != nil && signingCert.GetId() == cert.GetId() {
			res = append(res, application)
		}
	}
	return res, nil
}

// MigrateCert moves a token signing cert to another algorithm, such as RSA to ML-DSA: a new key pair of that
// algorithm becomes the current key with a new "kid", the old public key stays in the JWKS for the tokens it signed,
// and the applications signing with the cert switch their signing method, all in one transaction. With dryRun, only
// the plan is returned.
func MigrateCert(cert *object.Cert, toAlgorithm string, dryRun bool, lang string) (*CertMigration, error) {
	if err := edition.Require(edition.Commercial, edition.FeaturePqcMigration); err != nil {
		return nil, err
	}
	if cert.Type != "x509" {
		return nil, fmt.Errorf(i18n.Translate(lang, "enterprise:Only the x509 certs that sign tokens can be migrated, the cert: %s is %s"), cert.GetId(), cert.Type)
	}
	if cert.IsHsmKey() {
		return nil, fmt.Errorf(i18n.Translate(lang, "enterprise:The private key of the cert: %s is in the HSM and cannot be migrated"), cert.GetId())
	}
	if !isMigrationTarget(toAlgorithm) {
		return nil, fmt.Errorf(i18n.Translate(lang, "enterprise:Unsupported algorithm: %s"), toAlgorithm)
	}
	if toAlgorithm == cert.CryptoAlgorithm {
		return nil, fmt.Errorf(i18n.Translate(lang, "enterprise:The cert: %s already uses %s"), cert.GetId(), toAlgorithm)
	}

	migrated := *cert
	migrated.CryptoAlgorithm = toAlgorithm
	migrated.BitSize = 0
	if strings.HasPrefix(toAlgorithm, "RS") || strings.HasPrefix(toAlgorithm, "PS") {
		migrated.BitSize = max(cert.BitSize, 3072)
	}
	if err := applyCertCryptoPolicy(&migrated, false, lang); err != nil {
		return nil, err
	}

	applications, err := getApplicationsSignedByCert(cert)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	res := &CertMigration{
		Cert:          cert.GetId(),
		FromAlgorithm: cert.CryptoAlgorithm,
		ToAlgorithm:   toAlgorithm,
		KeyId:         fmt.Sprintf("%s-%s", cert.Name, now.Format("20060102150405")),
		PreviousKeyId: cert.GetKeyId(),
		Applications:  []*CertMigrationApplication{},
	}
	for _, application := range applications {
		fromMethod := application.TokenSigningMethod
		if fromMethod == "" {
			fromMethod = "RS256"
		}
		res.Applications = append(res.Applications, &CertMigrationApplication{
			Owner:        application.Owner,
			Name:         application.Name,
			Organization: application.Organization,
			FromMethod:   fromMethod,
			ToMethod:     toAlgorithm,
		})
		if policy := getCryptoPolicyOfOwner(application.Organization); !isAllowedByCryptoPolicy(policy, toAlgorithm, migrated.BitSize) {
			return nil, fmt.Errorf(i18n.Translate(lang, "enterprise:The crypto policy %s of the organization does not allow %s, use one of: %s"),
				policy, toAlgorithm, getCryptoPolicyAlgorithms(policy))
		}
	}
	if dryRun {
		return res, nil
	}

	migrated.Certificate = ""
	migrated.PrivateKey = ""
	if migrated.ExpireInYears <= 0 {
		migrated.ExpireInYears = 1
	}
	if err = migrated.PopulateContent(); err != nil {
		return nil, err
	}
	migrated.PreviousKeyId = res.PreviousKeyId
	migrated.PreviousCertificate = cert.Certificate
	migrated.KeyId = res.KeyId
	migrated.RotatedTime = util.GetCurrentTime()
	if expireTime, err := util.GetCertExpireTime(migrated.Certificate); err == nil {
		migrated.ExpireTime = expireTime
	}

	session := object.GetOrmer().Engine.NewSession()
	defer session.Close()
	if err = session.Begin(); err != nil {
		return nil, err
	}
	_, err = session.ID(core.PK{cert.Owner, cert.Name}).
		Cols("crypto_algorithm", "bit_size", "certificate", "private_key", "key_id", "previous_key_id", "previous_certificate", "rotated_time", "expire_time").
		Update(&migrated)
	if err != nil {
		_ = session.Rollback()
		return nil, err
	}
	for _, application := range applications {
		_, err = session.ID(core.PK{application.Owner, application.Name}).Cols("token_signing_method").
			Update(&object.Application{TokenSigningMethod: toAlgorithm})
		if err != nil {
			_ = session.Rollback()
			return nil, err
		}
	}
	if err = session.Commit(); err != nil {
		return nil, err
	}

	*cert = migrated
	res.Applied = true
	return res, nil
}
