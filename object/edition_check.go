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
	"encoding/json"
	"strings"

	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/ee/gm"
	"github.com/casdoor/casdoor/util"
)

// The settings of paid features are refused when saved without a license, so that they are never kept
// while silently not taking effect

func CheckApplicationEdition(application *Application) error {
	if application == nil {
		return nil
	}
	if application.TokenSigningMethod == gm.Alg {
		if err := edition.Require(edition.Enterprise, edition.FeatureGuomi); err != nil {
			return err
		}
	}
	if application.IsCertLoginEnabled() {
		if err := edition.Require(edition.Enterprise, edition.FeatureCertLogin); err != nil {
			return err
		}
	}
	if err := CheckProvisioningConfig(application); err != nil {
		return err
	}
	if application.FormFill != nil && application.FormFill.Enabled {
		if err := edition.Require(edition.Enterprise, edition.FeatureFormFill); err != nil {
			return err
		}
	}
	if edition.Has(edition.Commercial) {
		return nil
	}
	if application.EnableExclusiveSignin {
		return edition.Require(edition.Commercial, edition.FeatureExclusiveSignin)
	}
	if application.InactiveTimeoutMinutes > 0 {
		return edition.Require(edition.Commercial, edition.FeatureInactiveTimeout)
	}
	if util.InSlice(application.GrantTypes, MobileOneClickGrantType) {
		return edition.Require(edition.Commercial, edition.FeatureMobileOneClick)
	}
	if (application.PortalUrl != "" || application.HideInPortal) && isApplicationPortalChanged(application) {
		return edition.Require(edition.Commercial, edition.FeaturePortal)
	}
	return nil
}

// Portal settings saved earlier, e.g. with a license that has since expired, stay savable as long as they are
// unchanged, so that the rest of the application or organization can still be edited

func isApplicationPortalChanged(application *Application) bool {
	old := Application{Owner: application.Owner, Name: application.Name}
	existed, err := ormer.Engine.Get(&old)
	if err != nil || !existed {
		return true
	}
	return old.PortalUrl != application.PortalUrl || old.HideInPortal != application.HideInPortal
}

func isOrganizationPortalChanged(organization *Organization) bool {
	old, err := getOrganization(organization.Owner, organization.Name)
	if err != nil || old == nil {
		return true
	}
	return util.StructToJson(old.Portal) != util.StructToJson(organization.Portal)
}

// CheckApplicationFooterEdition refuses a new footer for the entry pages without a license. An application that
// already has one can still be saved with it unchanged, the entry pages then show the default footer instead.
func CheckApplicationFooterEdition(application *Application, oldFooterHtml string) error {
	if application == nil || strings.TrimSpace(application.FooterHtml) == "" || application.FooterHtml == oldFooterHtml {
		return nil
	}
	return edition.Require(edition.Commercial, edition.FeatureCustomFooter)
}

func CheckOrganizationEdition(organization *Organization) error {
	if organization == nil {
		return nil
	}
	if err := checkOrganizationEnterpriseEdition(organization); err != nil {
		return err
	}
	if edition.Has(edition.Commercial) {
		return nil
	}
	if organization.EnableExclusiveSignin {
		return edition.Require(edition.Commercial, edition.FeatureExclusiveSignin)
	}
	if len(organization.IdJagIssuers) > 0 {
		return edition.Require(edition.Commercial, edition.FeatureIdJag)
	}
	if !organization.SecurityPolicy.isEmpty() {
		return edition.Require(edition.Commercial, edition.FeatureSecurityPolicy)
	}
	if organization.IsTrusted {
		return edition.Require(edition.Commercial, edition.FeatureTrustedOrg)
	}
	if !organization.Portal.isEmpty() && isOrganizationPortalChanged(organization) {
		return edition.Require(edition.Commercial, edition.FeaturePortal)
	}
	return nil
}

func checkOrganizationEnterpriseEdition(organization *Organization) error {
	if edition.Has(edition.Enterprise) {
		return nil
	}
	if organization.PasswordType == "pbkdf2-sm3" {
		return edition.Require(edition.Enterprise, edition.FeatureGuomi)
	}
	policy := organization.EnterprisePolicy
	if policy == nil {
		return nil
	}
	if policy.SeparationOfDuties {
		return edition.Require(edition.Enterprise, edition.FeatureAdminSeparation)
	}
	if policy.TamperProofRecords {
		return edition.Require(edition.Enterprise, edition.FeatureTamperProofLogs)
	}
	if len(policy.EncryptedFields) > 0 {
		return edition.Require(edition.Enterprise, edition.FeatureFieldEncryption)
	}
	if len(policy.SodRules) > 0 {
		return edition.Require(edition.Enterprise, edition.FeatureSod)
	}
	if policy.RecordConsents {
		return edition.Require(edition.Enterprise, edition.FeatureConsentLog)
	}
	if len(policy.DelegatedAdmins) > 0 {
		return edition.Require(edition.Enterprise, edition.FeatureDelegatedAdmin)
	}
	if policy.CryptoPolicy != "" {
		return edition.Require(edition.Enterprise, edition.FeatureCryptoPolicy)
	}
	if policy.CertLogin.IsEnabled() {
		return edition.Require(edition.Enterprise, edition.FeatureCertLogin)
	}
	return nil
}

// CheckCertEdition refuses SM2 certs and the certs with the key in an HSM without an enterprise edition license
func CheckCertEdition(cert *Cert) error {
	if cert != nil && cert.IsHsmKey() {
		if err := edition.Require(edition.Enterprise, edition.FeatureHsm); err != nil {
			return err
		}
	}
	if cert != nil && cert.CryptoAlgorithm == gm.Alg {
		return edition.Require(edition.Enterprise, edition.FeatureGuomi)
	}
	return nil
}

// CheckSyncerEdition is checked when a syncer is saved, isNew when it is added
func CheckSyncerEdition(syncer *Syncer, isNew bool) error {
	if syncer == nil || edition.Has(edition.Commercial) {
		return nil
	}
	if syncer.Type == "Keycloak" {
		return edition.Require(edition.Commercial, edition.FeatureKeycloakSyncer)
	}
	if isNew {
		count, err := GetSyncerCount("", "", "", "")
		if err != nil {
			return err
		}
		if count >= 1 {
			return edition.Require(edition.Commercial, edition.FeatureMultipleSyncers)
		}
	}
	return nil
}

// isEmpty tells whether no setting of the policy is turned on, as the organization page sends an object of
// zero values once the security tab is opened
func (policy *SecurityPolicy) isEmpty() bool {
	if policy == nil {
		return true
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return false
	}
	fields := map[string]interface{}{}
	if err = json.Unmarshal(data, &fields); err != nil {
		return false
	}
	for _, value := range fields {
		switch v := value.(type) {
		case nil:
		case bool:
			if v {
				return false
			}
		case float64:
			if v != 0 {
				return false
			}
		case string:
			if v != "" {
				return false
			}
		case []interface{}:
			if len(v) > 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
