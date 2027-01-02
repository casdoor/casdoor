// Copyright 2021 The Casdoor Authors. All Rights Reserved.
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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

type SigninMethod struct {
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	DisplayName string `xorm:"varchar(100)" json:"displayName"`
	Rule        string `json:"rule"`
	SkipMfa     bool   `json:"skipMfa,omitempty"`
}

const (
	// SigninMethodRuleHidePassword disables a signin method instead of only hiding it
	// in the login page. The rule was named "Hide-Password" when it was added, so the
	// applications configured before the rename still store the legacy value.
	SigninMethodRuleHidePassword       = "Hide password"
	SigninMethodRuleHidePasswordLegacy = "Hide-Password"

	// SigninMethodRuleMagicLinkSignup lets a magic link sent to an address without an
	// account create that account, the "Sign in only" rule signs existing users in.
	SigninMethodRuleMagicLinkSignup = "Sign in or sign up"
)

func (signinMethod *SigninMethod) IsHidden() bool {
	if signinMethod == nil {
		return false
	}

	return signinMethod.Rule == SigninMethodRuleHidePassword || signinMethod.Rule == SigninMethodRuleHidePasswordLegacy
}

type SignupItem struct {
	Name        string   `json:"name"`
	Visible     bool     `json:"visible"`
	Required    bool     `json:"required"`
	Prompted    bool     `json:"prompted"`
	Type        string   `json:"type"`
	CustomCss   string   `json:"customCss"`
	Label       string   `json:"label"`
	Placeholder string   `json:"placeholder"`
	Options     []string `json:"options"`
	Regex       string   `json:"regex"`
	Rule        string   `json:"rule"`
}

type SigninItem struct {
	Name        string `json:"name"`
	Visible     bool   `json:"visible"`
	Label       string `json:"label"`
	CustomCss   string `json:"customCss"`
	Placeholder string `json:"placeholder"`
	Rule        string `json:"rule"`
	IsCustom    bool   `json:"isCustom"`
}

type SamlItem struct {
	Name       string `json:"name"`
	NameFormat string `json:"nameFormat"`
	Value      string `json:"value"`
}

type JwtItem struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Value    string `json:"value"`
	Type     string `json:"type"`
}

type ScopeItem struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Tools       []string `json:"tools"` // MCP tools allowed by this scope
}

// UnmarshalJSON also takes a scope given by its name alone, as in ["openid", "profile"]
func (item *ScopeItem) UnmarshalJSON(data []byte) error {
	var name string
	if json.Unmarshal(data, &name) == nil {
		*item = ScopeItem{Name: name}
		return nil
	}

	type scopeItem ScopeItem
	if err := json.Unmarshal(data, (*scopeItem)(item)); err != nil {
		return fmt.Errorf("a scope should be a name or an object like {\"name\": \"openid\"}, not: %s", string(data))
	}
	return nil
}

type Application struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`

	DisplayName                  string          `xorm:"varchar(100)" json:"displayName"`
	Category                     string          `xorm:"varchar(20)" json:"category"`
	Type                         string          `xorm:"varchar(20)" json:"type"`
	Scopes                       []*ScopeItem    `xorm:"mediumtext" json:"scopes"`
	Logo                         string          `xorm:"varchar(200)" json:"logo"`
	LogoDark                     string          `xorm:"varchar(200)" json:"logoDark"`
	Title                        string          `xorm:"varchar(100)" json:"title"`
	Favicon                      string          `xorm:"varchar(200)" json:"favicon"`
	Order                        int             `json:"order"`
	HomepageUrl                  string          `xorm:"text" json:"homepageUrl"`
	Description                  string          `xorm:"mediumtext" json:"description"`
	Organization                 string          `xorm:"varchar(100)" json:"organization"`
	Cert                         string          `xorm:"varchar(100)" json:"cert"`
	DefaultGroup                 string          `xorm:"varchar(100)" json:"defaultGroup"`
	DefaultTag                   string          `xorm:"varchar(100)" json:"defaultTag"`
	HeaderHtml                   string          `xorm:"mediumtext" json:"headerHtml"`
	PageHtml                     string          `xorm:"mediumtext" json:"pageHtml"`
	EnableCustomScript           bool            `json:"enableCustomScript"`
	EnablePassword               bool            `json:"enablePassword"`
	EnableSignUp                 bool            `json:"enableSignUp"`
	DisableSelfSignup            bool            `json:"disableSelfSignup"`
	SignupApproval               bool            `json:"signupApproval"`
	EnableGuestSignin            bool            `json:"enableGuestSignin"`
	GuestSigninIpLimit           int             `json:"guestSigninIpLimit"`
	GuestSigninDailyLimit        int             `json:"guestSigninDailyLimit"`
	DisableSignin                bool            `json:"disableSignin"`
	EnableSigninSession          bool            `json:"enableSigninSession"`
	EnableAutoSignin             bool            `json:"enableAutoSignin"`
	EnableCodeSignin             bool            `json:"enableCodeSignin"`
	CodeSigninGroups             []string        `xorm:"varchar(1000)" json:"codeSigninGroups"`
	EnableExclusiveSignin        bool            `json:"enableExclusiveSignin"`
	MaxSessions                  int             `json:"maxSessions"`
	InactiveTimeoutMinutes       int             `json:"inactiveTimeoutMinutes"`
	EnableSamlCompress           bool            `json:"enableSamlCompress"`
	EnableSamlC14n10             bool            `json:"enableSamlC14n10"`
	EnableSamlPostBinding        bool            `json:"enableSamlPostBinding"`
	DisableSamlAttributes        bool            `json:"disableSamlAttributes"`
	EnableSamlAssertionSignature bool            `json:"enableSamlAssertionSignature"`
	UseEmailAsSamlNameId         bool            `json:"useEmailAsSamlNameId"`
	SamlNameIdTemplate           string          `xorm:"mediumtext" json:"samlNameIdTemplate"`
	EnableWebAuthn               bool            `json:"enableWebAuthn"`
	EnableLinkWithEmail          bool            `json:"enableLinkWithEmail"`
	OrgChoiceMode                string          `json:"orgChoiceMode"`
	SamlReplyUrl                 string          `xorm:"varchar(500)" json:"samlReplyUrl"`
	SamlSingleLogoutUrl          string          `xorm:"mediumtext" json:"samlSingleLogoutUrl"`
	Providers                    []*ProviderItem `xorm:"mediumtext" json:"providers"`
	SigninMethods                []*SigninMethod `xorm:"text" json:"signinMethods"`
	SignupItems                  []*SignupItem   `xorm:"text" json:"signupItems"`
	SigninItems                  []*SigninItem   `xorm:"mediumtext" json:"signinItems"`
	GrantTypes                   []string        `xorm:"varchar(1000)" json:"grantTypes"`
	OrganizationObj              *Organization   `xorm:"-" json:"organizationObj"`
	CertPublicKey                string          `xorm:"-" json:"certPublicKey"`
	Tags                         []string        `xorm:"mediumtext" json:"tags"`
	Group                        string          `xorm:"varchar(100)" json:"group"`
	PortalUrl                    string          `xorm:"varchar(500)" json:"portalUrl"`
	HideInPortal                 bool            `json:"hideInPortal"`
	SamlAttributes               []*SamlItem     `xorm:"varchar(1000)" json:"samlAttributes"`
	SamlHashAlgorithm            string          `xorm:"varchar(20)" json:"samlHashAlgorithm"`
	SamlC14nPrefix               string          `xorm:"varchar(100)" json:"samlC14nPrefix"`
	IsShared                     bool            `json:"isShared"`
	ExternalUsers                []string        `xorm:"mediumtext" json:"externalUsers"`
	ExternalGroups               []string        `xorm:"mediumtext" json:"externalGroups"`
	IpRestriction                string          `json:"ipRestriction"`

	// the providers whose accounts the application (an agent) may use for the user, see VaultCredential
	VaultProviders []string `xorm:"varchar(1000)" json:"vaultProviders"`
	// the RFC 9396 authorization_details types the application may ask the user to approve
	AuthorizationDetailsTypes []string `xorm:"varchar(1000)" json:"authorizationDetailsTypes"`
	// the user approves an action of the application with a passkey, whose signature covers the action
	RequirePasskeyForApproval bool `json:"requirePasskeyForApproval"`
	// how many agents may act in a chain of token exchanges that reaches the application, 0 for no limit
	MaxDelegationDepth int `json:"maxDelegationDepth"`

	ClientId                string                 `xorm:"varchar(100)" json:"clientId"`
	ClientSecret            string                 `xorm:"varchar(100)" json:"clientSecret"`
	ClientCert              string                 `xorm:"varchar(100)" json:"clientCert"`
	FederatedCredentials    []*FederatedCredential `xorm:"mediumtext" json:"federatedCredentials"`
	RedirectUris            []string               `xorm:"text" json:"redirectUris"`
	BackchannelLogoutUri    string                 `xorm:"varchar(500)" json:"backchannelLogoutUri"`
	ForcedRedirectOrigin    string                 `xorm:"varchar(100)" json:"forcedRedirectOrigin"`
	TokenFormat             string                 `xorm:"varchar(100)" json:"tokenFormat"`
	TokenSigningMethod      string                 `xorm:"varchar(100)" json:"tokenSigningMethod"`
	TokenFields             []string               `xorm:"varchar(1000)" json:"tokenFields"`
	TokenAttributes         []*JwtItem             `xorm:"mediumtext" json:"tokenAttributes"`
	TokenGroupFormat        string                 `xorm:"varchar(100)" json:"tokenGroupFormat"`
	ExpireInHours           float64                `json:"expireInHours"`
	RefreshExpireInHours    float64                `json:"refreshExpireInHours"`
	DisableRefreshRotation  bool                   `json:"disableRefreshRotation"`
	CookieExpireInHours     int64                  `json:"cookieExpireInHours"`
	EnableSlidingSession    bool                   `json:"enableSlidingSession"`
	EnableStepUpMfa         bool                   `json:"enableStepUpMfa"`
	StepUpMfaTypes          []string               `xorm:"varchar(200)" json:"stepUpMfaTypes"`
	StepUpExpireInSeconds   int                    `json:"stepUpExpireInSeconds"`
	SignupUrl               string                 `xorm:"text" json:"signupUrl"`
	SigninUrl               string                 `xorm:"text" json:"signinUrl"`
	ForgetUrl               string                 `xorm:"text" json:"forgetUrl"`
	AffiliationUrl          string                 `xorm:"text" json:"affiliationUrl"`
	IpWhitelist             string                 `xorm:"varchar(200)" json:"ipWhitelist"`
	TermsOfUse              string                 `xorm:"varchar(200)" json:"termsOfUse"`
	PrivacyPolicy           string                 `xorm:"mediumtext" json:"privacyPolicy"`
	SignupHtml              string                 `xorm:"mediumtext" json:"signupHtml"`
	SigninHtml              string                 `xorm:"mediumtext" json:"signinHtml"`
	ThemeData               *ThemeData             `xorm:"json" json:"themeData"`
	FooterHtml              string                 `xorm:"mediumtext" json:"footerHtml"`
	FormCss                 string                 `xorm:"text" json:"formCss"`
	FormCssMobile           string                 `xorm:"text" json:"formCssMobile"`
	FormOffset              int                    `json:"formOffset"`
	FormSideHtml            string                 `xorm:"mediumtext" json:"formSideHtml"`
	FormBackgroundUrl       string                 `xorm:"varchar(200)" json:"formBackgroundUrl"`
	FormBackgroundUrlMobile string                 `xorm:"varchar(200)" json:"formBackgroundUrlMobile"`
	FormBackgroundUrlDark   string                 `xorm:"varchar(200)" json:"formBackgroundUrlDark"`
	FormBackgroundUrls      []string               `xorm:"text" json:"formBackgroundUrls"`

	// PreviousClientSecret stays valid until PreviousClientSecretExpireTime (RFC3339), so that a rotated
	// secret can be rolled out to the clients without a moment in which they all fail
	PreviousClientSecret           string `xorm:"varchar(100)" json:"previousClientSecret"`
	PreviousClientSecretExpireTime string `xorm:"varchar(100)" json:"previousClientSecretExpireTime"`

	FailedSigninLimit      int `json:"failedSigninLimit"`
	FailedSigninFrozenTime int `json:"failedSigninFrozenTime"`
	CodeResendTimeout      int `json:"codeResendTimeout"`

	CustomScopes []*ScopeDescription `xorm:"mediumtext" json:"customScopes"`

	// Reverse proxy fields
	Domain       string   `xorm:"varchar(100)" json:"domain"`
	OtherDomains []string `xorm:"text" json:"otherDomains"`
	UpstreamHost string   `xorm:"varchar(100)" json:"upstreamHost"`
	SslMode      string   `xorm:"varchar(100)" json:"sslMode"`
	SslCert      string   `xorm:"varchar(100)" json:"sslCert"`

	// FormFill signs users into legacy systems without SSO by filling their sign-in forms with the managed accounts
	FormFill *FormFill `xorm:"json" json:"formFill"`

	Provisioning *ProvisioningConfig `xorm:"json" json:"provisioning"`

	CertObj *Cert `xorm:"-"`

	RegistrationAccessToken string `xorm:"varchar(100)" json:"registrationAccessToken"`
	TokenEndpointAuthMethod string `xorm:"varchar(100)" json:"tokenEndpointAuthMethod"`

	RequirePushedAuthorizationRequests bool `json:"requirePushedAuthorizationRequests"`
}

// IsMfaSkippedForSigninMethod tells whether a sign-in by the method goes without the MFA
// challenge, for an organization that trusts the method (e.g. the mailbox of a magic link)
func (application *Application) IsMfaSkippedForSigninMethod(name string) bool {
	if application == nil || name == "" {
		return false
	}

	for _, signinMethod := range application.SigninMethods {
		if signinMethod != nil && signinMethod.Name == name {
			return signinMethod.SkipMfa
		}
	}

	return false
}

// IsMfaSkippedForProvider tells whether a sign-in by the provider goes without the MFA
// challenge, for an identity provider that already authenticates the user strongly
func (application *Application) IsMfaSkippedForProvider(providerName string) bool {
	if application == nil {
		return false
	}

	providerItem := application.GetProviderItem(providerName)
	return providerItem != nil && providerItem.SkipMfa
}

func (application *Application) HasSigninMethod(name string) bool {
	if application == nil {
		return false
	}

	for _, signinMethod := range application.SigninMethods {
		if signinMethod != nil && signinMethod.Name == name && !signinMethod.IsHidden() {
			return true
		}
	}

	return false
}

func GetApplicationCount(owner, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&Application{})
}

func GetOrganizationApplicationCount(owner, organization, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Where("organization = ? or is_shared = ? ", organization, true).Count(&Application{})
}

func GetApplications(owner string) ([]*Application, error) {
	applications := []*Application{}
	err := ormer.Engine.Desc("created_time").Find(&applications, &Application{Owner: owner})
	if err != nil {
		return applications, err
	}

	return applications, nil
}

func GetOrganizationApplications(owner string, organization string) ([]*Application, error) {
	applications := []*Application{}
	err := ormer.Engine.Desc("created_time").Where("organization = ? or is_shared = ? ", organization, true).Find(&applications, &Application{})
	if err != nil {
		return applications, err
	}

	return applications, nil
}

func GetPaginationApplications(owner string, offset, limit int, field, value, sortField, sortOrder string) ([]*Application, error) {
	var applications []*Application
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&applications)
	if err != nil {
		return applications, err
	}

	return applications, nil
}

func GetPaginationOrganizationApplications(owner, organization string, offset, limit int, field, value, sortField, sortOrder string) ([]*Application, error) {
	applications := []*Application{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Where("organization = ? or is_shared = ? ", organization, true).Find(&applications, &Application{})
	if err != nil {
		return applications, err
	}

	return applications, nil
}

func getApplication(owner string, name string) (*Application, error) {
	if owner == "" || name == "" {
		return nil, nil
	}

	realApplicationName, sharedOrg := util.GetSharedOrgFromApp(name)

	application := Application{Owner: owner, Name: realApplicationName}
	existed, err := ormer.Engine.Get(&application)
	if err != nil {
		return nil, err
	}

	if application.IsShared && sharedOrg != "" {
		application.Organization = sharedOrg
	}

	if existed {
		err = extendApplicationWithProviders(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithOrg(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithSigninMethods(&application)
		if err != nil {
			return nil, err
		}
		err = extendApplicationWithSigninItems(&application)
		if err != nil {
			return nil, err
		}

		return &application, nil
	} else {
		return nil, nil
	}
}

func GetApplicationByOrganizationAndName(organization string, name string) (*Application, error) {
	if organization == "" || name == "" {
		return nil, nil
	}

	realApplicationName, sharedOrg := util.GetSharedOrgFromApp(name)

	application := Application{}
	existed, err := ormer.Engine.Where("organization = ?", organization).And("name = ?", realApplicationName).Get(&application)
	if err != nil {
		return nil, err
	}

	if !existed {
		return nil, nil
	}

	if application.IsShared && sharedOrg != "" {
		application.Organization = sharedOrg
	}

	err = extendApplicationWithProviders(&application)
	if err != nil {
		return nil, err
	}

	err = extendApplicationWithOrg(&application)
	if err != nil {
		return nil, err
	}

	err = extendApplicationWithSigninMethods(&application)
	if err != nil {
		return nil, err
	}
	err = extendApplicationWithSigninItems(&application)
	if err != nil {
		return nil, err
	}

	return &application, nil
}

func GetApplicationByOrganizationName(organization string) (*Application, error) {
	application := Application{}
	existed, err := ormer.Engine.Where("organization=?", organization).Get(&application)
	if err != nil {
		return nil, err
	}

	if existed {
		err = extendApplicationWithProviders(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithOrg(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithSigninMethods(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithSigninItems(&application)
		if err != nil {
			return nil, err
		}

		return &application, nil
	} else {
		return nil, nil
	}
}

func GetApplicationByUser(user *User) (*Application, error) {
	if user.SignupApplication != "" {
		return getApplication("admin", user.SignupApplication)
	}

	// users without a signup application should get the organization's default one
	application, err := GetDefaultApplication(util.GetId("admin", user.Owner))
	if err != nil {
		return GetApplicationByOrganizationName(user.Owner)
	}

	return application, nil
}

func GetApplicationByUserId(userId string) (application *Application, err error) {
	_, name, err := util.GetOwnerAndNameFromIdWithError(userId)
	if err != nil {
		return nil, err
	}
	if IsAppUser(userId) {
		application, err = getAppUserApplication(name)
		return
	}

	user, err := GetUser(userId)
	if err != nil {
		return nil, err
	}
	application, err = GetApplicationByUser(user)
	return
}

func GetApplicationByClientId(clientId string) (*Application, error) {
	application := Application{}

	realClientId, sharedOrg := clientId, ""
	// a URL client_id may contain "-org-" in its path
	if !IsClientIdMetadataUrl(clientId) {
		realClientId, sharedOrg = util.GetSharedOrgFromApp(clientId)
	}

	existed, err := ormer.Engine.Where("client_id=?", realClientId).Get(&application)
	if err != nil {
		return nil, err
	}

	if application.IsShared && sharedOrg != "" {
		application.Organization = sharedOrg
	}

	if existed {
		err = extendApplicationWithProviders(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithOrg(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithSigninMethods(&application)
		if err != nil {
			return nil, err
		}

		err = extendApplicationWithSigninItems(&application)
		if err != nil {
			return nil, err
		}

		return &application, nil
	} else {
		return nil, nil
	}
}

func GetApplication(id string) (*Application, error) {
	owner, name, err := util.GetOwnerAndNameFromIdWithError(id)
	if err != nil {
		return nil, err
	}
	return getApplication(owner, name)
}

// ErrApplicationScopesPreconditionFailed is returned when an If-Match
// precondition on the application's scopes does not match the stored scopes.
var ErrApplicationScopesPreconditionFailed = errors.New("the application scopes have changed since they were read, re-read the application and retry")

// ApplicationScopesETag returns a strong ETag value (without quotes) for an
// application's scopes, so clients can guard a scopes update with If-Match
// and avoid silently overwriting a concurrent edit.
func ApplicationScopesETag(scopes []*ScopeItem) string {
	if scopes == nil {
		scopes = []*ScopeItem{}
	}
	data, err := json.Marshal(scopes)
	if err != nil {
		data = []byte("[]")
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ScopesETagMatches reports whether an If-Match header value matches the
// current scopes. It accepts a bare or quoted ETag and "*" (any current
// value, for an application that exists).
func ScopesETagMatches(ifMatch string, scopes []*ScopeItem) bool {
	ifMatch = strings.TrimSpace(ifMatch)
	if ifMatch == "*" {
		return true
	}
	ifMatch = strings.TrimPrefix(ifMatch, "W/")
	ifMatch = strings.Trim(ifMatch, "\"")
	if ifMatch == "" {
		return false
	}
	return ifMatch == ApplicationScopesETag(scopes)
}

func getApplicationRawScopes(owner string, name string) (string, error) {
	var row struct {
		Scopes string `xorm:"scopes"`
	}
	_, err := ormer.Engine.Table(&Application{}).Where("owner = ? and name = ?", owner, name).Cols("scopes").Get(&row)
	return row.Scopes, err
}

func UpdateApplication(id string, application *Application, isGlobalAdmin bool, lang string, columns []string) (bool, error) {
	return updateApplication(id, application, isGlobalAdmin, lang, columns, "")
}

// UpdateApplicationWithIfMatch is UpdateApplication with an optional If-Match
// precondition on the application's scopes. When ifMatch is non-empty and no
// longer matches the stored scopes, nothing is written and
// ErrApplicationScopesPreconditionFailed is returned. The write itself is
// guarded by the scopes value read here, so a concurrent scopes change
// between the check and the update also fails instead of being overwritten.
func UpdateApplicationWithIfMatch(id string, application *Application, isGlobalAdmin bool, lang string, columns []string, ifMatch string) (bool, error) {
	return updateApplication(id, application, isGlobalAdmin, lang, columns, ifMatch)
}

func updateApplication(id string, application *Application, isGlobalAdmin bool, lang string, columns []string, ifMatch string) (bool, error) {
	owner, name, err := util.GetOwnerAndNameFromIdWithError(id)
	if err != nil {
		return false, err
	}
	oldApplication, err := getApplication(owner, name)
	if oldApplication == nil {
		return false, err
	}

	if ifMatch != "" && !ScopesETagMatches(ifMatch, oldApplication.Scopes) {
		return false, ErrApplicationScopesPreconditionFailed
	}

	if !isGlobalAdmin && oldApplication.Organization != application.Organization {
		return false, errors.New(i18n.Translate(lang, "auth:Unauthorized operation"))
	}

	if !isGlobalAdmin {
		err = CheckApplicationCustomHtml(application, oldApplication)
		if err != nil {
			return false, err
		}
	}

	if len(columns) == 0 || util.InSlice(columns, "footer_html") {
		err = CheckApplicationFooterEdition(application, oldApplication.FooterHtml)
		if err != nil {
			return false, err
		}
	}

	application.Owner = owner

	if name == "app-built-in" {
		application.Name = name
	}

	if name != application.Name {
		err = applicationChangeTrigger(name, application.Name)
		if err != nil {
			return false, err
		}
	}

	applicationByClientId, err := GetApplicationByClientId(application.ClientId)
	if err != nil {
		return false, err
	}

	if oldApplication.ClientId != application.ClientId && applicationByClientId != nil {
		return false, err
	}

	if application.IsShared == true && application.Organization != "built-in" {
		return false, fmt.Errorf("only applications belonging to built-in organization can be shared")
	}

	err = checkMultipleCaptchaProviders(application, lang)
	if err != nil {
		return false, err
	}

	err = validateCustomScopes(application.CustomScopes, lang)
	if err != nil {
		return false, err
	}

	for _, providerItem := range application.Providers {
		providerItem.Provider = nil
	}

	session := ormer.Engine.ID(core.PK{owner, name}).Where("organization = ?", oldApplication.Organization)
	if ifMatch != "" {
		rawScopes, err := getApplicationRawScopes(owner, name)
		if err != nil {
			return false, err
		}
		if rawScopes == "" {
			session = session.Where("(scopes is null or scopes = ?)", "")
		} else {
			session = session.Where("scopes = ?", rawScopes)
		}
	}
	if len(columns) > 0 {
		session = session.MustCols(columns...)
	} else {
		session = session.AllCols()
	}
	if application.ClientSecret == "***" {
		session = session.Omit("client_secret")
	}
	if application.PreviousClientSecret == "***" {
		session = session.Omit("previous_client_secret")
	}
	affected, err := session.Update(application)
	if err != nil {
		return false, err
	}
	if ifMatch != "" && affected == 0 {
		// Either a concurrent scopes change won the race, or the update
		// wrote identical values and the driver reported no affected rows.
		current, err := getApplication(owner, name)
		if err != nil || current == nil || !ScopesETagMatches(ifMatch, current.Scopes) {
			return false, ErrApplicationScopesPreconditionFailed
		}
		return true, nil
	}

	ClearProvisioningApplicationCache()
	return affected != 0, nil
}

func AddApplication(application *Application, lang string) (bool, error) {
	application.Owner = "admin"
	if application.CreatedTime == "" {
		application.CreatedTime = util.GetCurrentTime()
	}
	if application.Organization == "" {
		application.Organization = "built-in"
	}
	if application.ClientId == "" {
		application.ClientId = util.GenerateClientId()
	}
	if application.ClientSecret == "" {
		application.ClientSecret = util.GenerateClientSecret()
	}
	if application.TokenFormat == "" {
		tokenFormat, err := GetDefaultTokenFormat(application.Organization)
		if err != nil {
			return false, err
		}

		application.TokenFormat = tokenFormat
	}
	if len(application.TokenFields) == 0 {
		tokenFields, err := GetDefaultTokenFields(application.Organization)
		if err != nil {
			return false, err
		}

		application.TokenFields = tokenFields
	}
	if application.ExpireInHours == 0 {
		expireInHours, refreshExpireInHours, _ := getDcrTokenLifetimes(nil)
		application.ExpireInHours = expireInHours
		if application.RefreshExpireInHours == 0 {
			application.RefreshExpireInHours = refreshExpireInHours
		}
	}

	app, err := GetApplicationByClientId(application.ClientId)
	if err != nil {
		return false, err
	}

	if app != nil {
		return false, fmt.Errorf(i18n.Translate(lang, "general:The client ID: %s is already used by another application"), application.ClientId)
	}

	if application.IsShared == true && application.Organization != "built-in" {
		return false, fmt.Errorf("only applications belonging to built-in organization can be shared")
	}

	err = checkMultipleCaptchaProviders(application, lang)
	if err != nil {
		return false, err
	}

	// Initialize default values for required fields to prevent UI errors
	err = extendApplicationWithSignupItems(application)
	if err != nil {
		return false, err
	}

	err = extendApplicationWithSigninItems(application)
	if err != nil {
		return false, err
	}

	err = extendApplicationWithSigninMethods(application)
	if err != nil {
		return false, err
	}

	err = validateCustomScopes(application.CustomScopes, lang)
	if err != nil {
		return false, err
	}

	for _, providerItem := range application.Providers {
		providerItem.Provider = nil
	}

	affected, err := ormer.Engine.Insert(application)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func deleteApplication(application *Application) (bool, error) {
	affected, err := ormer.Engine.ID(core.PK{application.Owner, application.Name}).Where("organization = ?", application.Organization).Delete(&Application{})
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func DeleteApplication(application *Application) (bool, error) {
	if application.Name == "app-built-in" {
		return false, nil
	}

	return deleteApplication(application)
}
