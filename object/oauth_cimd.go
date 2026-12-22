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
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/casdoor/casdoor/util"
)

const (
	cimdTag             = "cimd"
	cimdOrganization    = "built-in"
	cimdMaxDocumentSize = 16 * 1024
	cimdFetchTimeout    = 5 * time.Second
	cimdRefreshInterval = time.Hour
)

// ClientIdMetadataDocument is the document a client publishes at the URL it uses as client_id
// (draft-ietf-oauth-client-id-metadata-document, used by MCP clients instead of registering)
type ClientIdMetadataDocument struct {
	ClientId     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	DynamicClientRegistrationRequest
}

var (
	cimdMutex     sync.Mutex
	cimdFetchedAt = map[string]time.Time{}
)

// IsClientIdMetadataUrl reports whether a client_id is the URL of a client ID metadata document:
// https, with a path, without credentials, fragment or dot segments
func IsClientIdMetadataUrl(clientId string) bool {
	if !strings.HasPrefix(clientId, "https://") || strings.Contains(clientId, "#") {
		return false
	}

	u, err := url.Parse(clientId)
	if err != nil || u.Host == "" || u.User != nil || u.Path == "" || u.Path == "/" {
		return false
	}

	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// IsClientIdMetadataDocumentSupported reports whether URL client_ids are accepted, which follows
// the dynamic client registration switch of the organization they are added to (built-in by default)
func IsClientIdMetadataDocumentSupported(organization string) bool {
	if organization == "" {
		organization = cimdOrganization
	}
	return IsDynamicClientRegistrationEnabled(organization)
}

var dcrDefaultOrganization atomic.Value

// GetDcrDefaultOrganization returns the organization that a registration without an organization goes to and that the
// origin-root discovery documents stand for, set in the global setting (built-in by default)
func GetDcrDefaultOrganization() string {
	organization, _ := dcrDefaultOrganization.Load().(string)
	if organization == "" {
		return "built-in"
	}
	return organization
}

// IsDynamicClientRegistrationEnabled reports whether clients can register themselves in an organization
func IsDynamicClientRegistrationEnabled(organization string) bool {
	org, err := GetOrganization(util.GetId("admin", organization))
	if err != nil || org == nil {
		return false
	}
	return org.DcrPolicy != "" && org.DcrPolicy != "disabled"
}

// GetApplicationByClientIdMetadata returns the application of a client_id. When the client_id is the URL
// of a client ID metadata document, the document is fetched and kept as an application tagged "cimd",
// fetched again once it is older than cimdRefreshInterval. The same client (ChatGPT, Claude, VS Code, ...) is
// used by the users of many organizations, so the application is a shared one of built-in, returned as the
// application of the organization passed in (built-in by default), which must accept URL client_ids.
func GetApplicationByClientIdMetadata(clientId string, organization string, lang string) (*Application, error) {
	if !IsClientIdMetadataUrl(clientId) {
		return GetApplicationByClientId(clientId)
	}

	cimdMutex.Lock()
	defer cimdMutex.Unlock()

	application, err := GetApplicationByClientId(clientId)
	if err != nil {
		return nil, err
	}
	if application != nil && !util.InSlice(application.Tags, cimdTag) {
		return application, nil
	}

	if organization == "" {
		organization = cimdOrganization
	}
	if !IsClientIdMetadataDocumentSupported(organization) {
		return nil, fmt.Errorf("client ID metadata documents are not accepted, enable dynamic client registration of the organization: %s first", organization)
	}

	// a client added to one organization before the applications were shared is shared on its next fetch
	if application != nil && application.IsShared && time.Since(cimdFetchedAt[clientId]) < cimdRefreshInterval {
		return getCimdApplicationOfOrganization(application, organization)
	}

	doc, err := fetchClientIdMetadataDocument(clientId)
	if err != nil {
		return nil, err
	}

	u, _ := url.Parse(clientId)
	host := u.Hostname()
	displayName := firstNonEmpty(doc.ClientName, host)
	if !strings.EqualFold(displayName, host) {
		displayName = fmt.Sprintf("%s (%s)", displayName, host)
	}
	homepageUrl := fmt.Sprintf("https://%s", u.Host)
	if clientUri, err := url.Parse(doc.ClientUri); err == nil && doc.ClientUri != "" && strings.EqualFold(clientUri.Hostname(), host) {
		homepageUrl = doc.ClientUri
	}

	if application == nil {
		org, err := GetOrganization(util.GetId("admin", cimdOrganization))
		if err != nil {
			return nil, err
		}
		if org == nil {
			return nil, fmt.Errorf("the organization: %s does not exist", cimdOrganization)
		}

		application = newDynamicClientApplication(&doc.DynamicClientRegistrationRequest, org, cimdTag)
		application.ClientId = clientId
		application.DisplayName = displayName
		application.HomepageUrl = homepageUrl
		application.IsShared = true
		setPrivateKeyJwtCredential(application, &doc.DynamicClientRegistrationRequest)

		affected, err := AddApplication(application, lang)
		if err != nil {
			return nil, err
		}
		if !affected {
			return nil, fmt.Errorf("failed to add the application for the client: %s", clientId)
		}
	} else {
		application.Organization = cimdOrganization
		application.IsShared = true
		application.DisplayName = displayName
		application.HomepageUrl = homepageUrl
		application.RedirectUris = doc.RedirectUris
		application.GrantTypes = doc.GrantTypes
		application.TermsOfUse = doc.TosUri
		application.PrivacyPolicy = doc.PolicyUri
		if doc.LogoUri != "" {
			application.Logo = doc.LogoUri
		}
		setPrivateKeyJwtCredential(application, &doc.DynamicClientRegistrationRequest)

		_, err = UpdateApplication(application.GetId(), application, true, lang, nil)
		if err != nil {
			return nil, err
		}
	}

	cimdFetchedAt[clientId] = time.Now()
	application, err = GetApplicationByClientId(clientId)
	if err != nil || application == nil {
		return application, err
	}
	return getCimdApplicationOfOrganization(application, organization)
}

// getCimdApplicationOfOrganization returns the shared application of a URL client_id as the application of an organization,
// with the sign-in settings, token policy and branding of the organization's default application, like a DCR client of the organization
func getCimdApplicationOfOrganization(application *Application, organization string) (*Application, error) {
	// an application loaded through the "-org-" suffix of a shared app already carries the organization,
	// but not its settings, so a shared CIMD application is projected again
	if application.Organization == organization && !util.InSlice(application.Tags, cimdTag) {
		return application, nil
	}

	org, err := getOrganization("admin", organization)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, fmt.Errorf("the organization: %s does not exist", organization)
	}

	// the stored application of a URL client_id lives in built-in, its logo is the built-in default one
	clientLogo := application.Logo
	if builtInApp, err := GetDefaultApplication(util.GetId("admin", cimdOrganization)); err == nil && builtInApp != nil && builtInApp.Logo == clientLogo {
		clientLogo = ""
	}

	application.Organization = organization
	defaultApp, err := GetDefaultApplication(util.GetId("admin", organization))
	if err != nil && org.DefaultApplication != "" {
		// the organization named a default application that cannot be loaded, the shared client's own
		// settings would silently apply the built-in policy to the organization's users
		return nil, err
	}
	if defaultApp != nil {
		application.Logo = firstNonEmpty(clientLogo, defaultApp.Logo)
		application.ThemeData = defaultApp.ThemeData
		application.FooterHtml = defaultApp.FooterHtml
		application.FormCss = defaultApp.FormCss
		application.SigninItems = defaultApp.SigninItems
		application.SigninMethods = defaultApp.SigninMethods
		application.Cert = defaultApp.Cert
		application.TokenSigningMethod = defaultApp.TokenSigningMethod
		application.Providers = defaultApp.Providers
		application.EnablePassword = defaultApp.EnablePassword
		application.EnableCodeSignin = defaultApp.EnableCodeSignin
		application.EnableWebAuthn = defaultApp.EnableWebAuthn
		application.EnableSigninSession = defaultApp.EnableSigninSession
		if defaultApp.ExpireInHours > 0 {
			application.ExpireInHours = defaultApp.ExpireInHours
		}
		if defaultApp.RefreshExpireInHours > 0 {
			application.RefreshExpireInHours = defaultApp.RefreshExpireInHours
		}
		if defaultApp.CookieExpireInHours > 0 {
			application.CookieExpireInHours = defaultApp.CookieExpireInHours
		}
	}
	if org.DefaultTokenFormat != "" {
		application.TokenFormat = org.DefaultTokenFormat
	}
	if org.DefaultTokenFields != nil {
		application.TokenFields = org.DefaultTokenFields
	}

	err = extendApplicationWithProviders(application)
	if err != nil {
		return nil, err
	}
	err = extendApplicationWithOrg(application)
	if err != nil {
		return nil, err
	}
	err = extendApplicationWithSigninMethods(application)
	if err != nil {
		return nil, err
	}
	err = extendApplicationWithSigninItems(application)
	if err != nil {
		return nil, err
	}
	return application, nil
}

// GetSigninApplicationOfOrganization returns the application a user signs in to: a shared application of a URL client_id
// is the application of the organization signed in to when it accepts URL client_ids, other applications are returned as they are
func GetSigninApplicationOfOrganization(application *Application, organization string) (*Application, error) {
	if application != nil && organization == "" {
		// an application loaded through the "-org-" suffix of a shared app names its organization itself
		organization = application.Organization
	}
	if application == nil || organization == "" || !util.InSlice(application.Tags, cimdTag) || !IsClientIdMetadataDocumentSupported(organization) {
		return application, nil
	}
	return getCimdApplicationOfOrganization(application, organization)
}

// GetApplicationOfOrganization returns the shared application of a URL client_id with the settings of an organization
// that an already issued grant belongs to. Unlike GetSigninApplicationOfOrganization, it does not require the organization
// to still accept new URL client_ids, so a grant keeps the policy it was issued under.
func GetApplicationOfOrganization(application *Application, organization string) (*Application, error) {
	if application == nil || organization == "" || !util.InSlice(application.Tags, cimdTag) {
		return application, nil
	}
	return getCimdApplicationOfOrganization(application, organization)
}

// GetCimdOrganization returns the organization a URL client_id works for: the organization of the user
// who signs in, as its application is shared. It returns "" for other client_ids.
func GetCimdOrganization(clientId string, user *User) string {
	if user == nil || !IsClientIdMetadataUrl(clientId) {
		return ""
	}
	return user.Owner
}

// getSigningApplication returns the application whose cert signs the tokens of a user of an organization: the shared
// application of a URL client_id signs with the cert of the organization's default application, like a DCR client of it
func getSigningApplication(application *Application, organization string) *Application {
	if application == nil || organization == "" || !application.IsShared || !IsClientIdMetadataUrl(application.ClientId) {
		return application
	}

	defaultApp, err := GetDefaultApplication(util.GetId("admin", organization))
	if err != nil || defaultApp == nil {
		return application
	}

	signingApplication := *application
	signingApplication.Organization = organization
	signingApplication.Cert = defaultApp.Cert
	signingApplication.TokenSigningMethod = defaultApp.TokenSigningMethod
	return &signingApplication
}

// getCertByApplicationOfToken returns the cert that verifies a token of an application, the shared application of a
// URL client_id signs with the cert of the organization of the token's user
func getCertByApplicationOfToken(application *Application, tokenString string) (*Cert, error) {
	if application.IsShared && IsClientIdMetadataUrl(application.ClientId) {
		getters := []func(string) (*Token, error){GetTokenByAccessToken, GetTokenByRefreshToken, GetTokenByIdToken}
		for _, getter := range getters {
			token, err := getter(tokenString)
			if err != nil {
				return nil, err
			}
			if token != nil {
				application = getSigningApplication(application, token.Organization)
				break
			}
		}
	}

	return GetCertByApplication(application)
}

func fetchClientIdMetadataDocument(clientId string) (*ClientIdMetadataDocument, error) {
	client := util.NewInternetOnlyHttpClient(cimdFetchTimeout)
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}

	req, err := http.NewRequest(http.MethodGet, clientId, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch the client metadata document: %s, %s", clientId, err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch the client metadata document: %s, status: %s", clientId, resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, cimdMaxDocumentSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > cimdMaxDocumentSize {
		return nil, fmt.Errorf("the client metadata document: %s is larger than %d bytes", clientId, cimdMaxDocumentSize)
	}

	doc := &ClientIdMetadataDocument{}
	err = json.Unmarshal(body, doc)
	if err != nil {
		return nil, fmt.Errorf("the client metadata document: %s is not valid JSON, %s", clientId, err.Error())
	}

	err = checkClientIdMetadataDocument(doc, clientId)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func checkClientIdMetadataDocument(doc *ClientIdMetadataDocument, clientId string) error {
	if doc.ClientId != clientId {
		return fmt.Errorf("the client_id: %s in the client metadata document doesn't match its URL: %s", doc.ClientId, clientId)
	}
	if doc.ClientSecret != "" {
		return fmt.Errorf("the client metadata document: %s must not contain client_secret", clientId)
	}
	if doc.TokenEndpointAuthMethod != "" && doc.TokenEndpointAuthMethod != "none" && doc.TokenEndpointAuthMethod != "private_key_jwt" {
		return fmt.Errorf("the token_endpoint_auth_method: %s of the client: %s is not supported, only \"none\" with PKCE and \"private_key_jwt\" are", doc.TokenEndpointAuthMethod, clientId)
	}
	if len(doc.RedirectUris) == 0 {
		return fmt.Errorf("the client metadata document: %s has no redirect_uris", clientId)
	}

	// Only full URLs, so that a redirect URI is never read as a host pattern
	for _, redirectUri := range doc.RedirectUris {
		u, err := url.Parse(redirectUri)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("the redirect URI: %s of the client: %s must be a full URL", redirectUri, clientId)
		}
	}

	if dcrErr := checkDcrClientMetadata(&doc.DynamicClientRegistrationRequest); dcrErr != nil {
		return fmt.Errorf("%s: %s", dcrErr.Error, dcrErr.ErrorDescription)
	}
	if len(doc.GrantTypes) == 0 {
		doc.GrantTypes = []string{"authorization_code"}
	}
	return nil
}
