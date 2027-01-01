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
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/proxy"
	"github.com/casdoor/casdoor/util"
	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

// FederatedCredential trusts the tokens of an external OIDC issuer (GitHub Actions, Kubernetes,
// a cloud workload identity, another IdP) as a credential of the application.
type FederatedCredential struct {
	Issuer     string `json:"issuer"`
	JwksUri    string `json:"jwksUri"`
	Subject    string `json:"subject"`
	Audience   string `json:"audience"`
	User       string `json:"user"`
	AutoSignup bool   `json:"autoSignup"`
	// Conditions are more claims the token must have, "claim=pattern" with * matching any text, e.g.
	// "repository_owner=my-org" for GitHub Actions or "kubernetes.io.namespace=prod" for Kubernetes
	Conditions []string `json:"conditions"`
}

const (
	federatedKeySetMaxAge      = time.Hour
	federatedKeySetMinInterval = time.Minute
	federatedTokenLeeway       = time.Minute
)

var federatedSigningMethods = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512", "EdDSA"}

type federatedKeySet struct {
	keySet    *jose.JSONWebKeySet
	fetchedAt time.Time
}

var (
	federatedKeySetCache = map[string]*federatedKeySet{}
	federatedKeySetMutex sync.Mutex
)

// fetchFederatedJson only reaches the Internet for a client that registered itself, as anyone can set its jwks_uri
func fetchFederatedJson(url string, v interface{}, internetOnly bool) error {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return fmt.Errorf("invalid URL: %s", url)
	}

	client := proxy.GetHttpClient(url)
	if internetOnly || edition.IsHosted() {
		client = util.NewInternetOnlyHttpClient(30 * time.Second)
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to fetch: %s, status: %d", url, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// isInlineJwks tells whether the JWKS is given as JSON instead of a URL, for an issuer whose keys can't be fetched,
// e.g. the service account issuer of a private Kubernetes cluster
func isInlineJwks(jwksUri string) bool {
	return strings.HasPrefix(strings.TrimSpace(jwksUri), "{")
}

func fetchFederatedKeySet(credential *FederatedCredential, internetOnly bool) (*jose.JSONWebKeySet, error) {
	jwksUri := credential.JwksUri
	if isInlineJwks(jwksUri) {
		keySet := &jose.JSONWebKeySet{}
		err := json.Unmarshal([]byte(strings.TrimSpace(jwksUri)), keySet)
		if err != nil {
			return nil, fmt.Errorf("the JWKS of issuer: %s is not valid JSON: %s", credential.Issuer, err.Error())
		}
		return keySet, nil
	}
	if jwksUri == "" {
		discovery := struct {
			Issuer  string `json:"issuer"`
			JwksUri string `json:"jwks_uri"`
		}{}
		err := fetchFederatedJson(strings.TrimSuffix(credential.Issuer, "/")+"/.well-known/openid-configuration", &discovery, internetOnly)
		if err != nil {
			return nil, err
		}
		if discovery.Issuer != credential.Issuer {
			return nil, fmt.Errorf("the issuer in the discovery document: %s does not match: %s", discovery.Issuer, credential.Issuer)
		}
		if discovery.JwksUri == "" {
			return nil, fmt.Errorf("the discovery document of issuer: %s has no jwks_uri", credential.Issuer)
		}
		jwksUri = discovery.JwksUri
	}

	keySet := &jose.JSONWebKeySet{}
	err := fetchFederatedJson(jwksUri, keySet, internetOnly)
	if err != nil {
		return nil, err
	}
	return keySet, nil
}

func findFederatedKey(keySet *jose.JSONWebKeySet, kid string) interface{} {
	keys := []jose.JSONWebKey{}
	for _, key := range keySet.Keys {
		if !key.IsPublic() || (key.Use != "" && key.Use != "sig") {
			continue
		}
		if kid == "" || key.KeyID == kid {
			keys = append(keys, key)
		}
	}

	if len(keys) != 1 {
		return nil
	}
	return keys[0].Key
}

// getFederatedKey reads the issuer's JWKS through a cache. An unknown key ID refetches the set,
// at most once per minute, so a rotated key is picked up without waiting for the cache to expire.
func getFederatedKey(credential *FederatedCredential, kid string, internetOnly bool) (interface{}, error) {
	federatedKeySetMutex.Lock()
	defer federatedKeySetMutex.Unlock()

	cacheKey := credential.Issuer + "|" + credential.JwksUri
	cached := federatedKeySetCache[cacheKey]
	if cached != nil && time.Since(cached.fetchedAt) < federatedKeySetMaxAge {
		key := findFederatedKey(cached.keySet, kid)
		if key != nil {
			return key, nil
		}
		if time.Since(cached.fetchedAt) < federatedKeySetMinInterval {
			return nil, fmt.Errorf("no signing key matches the key ID: %s for issuer: %s", kid, credential.Issuer)
		}
	}

	keySet, err := fetchFederatedKeySet(credential, internetOnly)
	if err != nil {
		return nil, err
	}
	federatedKeySetCache[cacheKey] = &federatedKeySet{keySet: keySet, fetchedAt: time.Now()}

	key := findFederatedKey(keySet, kid)
	if key == nil {
		return nil, fmt.Errorf("no signing key matches the key ID: %s for issuer: %s", kid, credential.Issuer)
	}
	return key, nil
}

func isFederatedSubjectMatched(pattern string, subject string) bool {
	if pattern == "" || subject == "" {
		return false
	}

	parts := strings.Split(pattern, "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	matched, err := regexp.MatchString("^"+strings.Join(parts, ".*")+"$", subject)
	return err == nil && matched
}

// getFederatedClaimValues reads a claim by its name, or by a dotted path into nested objects, e.g.
// "kubernetes.io.namespace" reads {"kubernetes.io": {"namespace": ...}}, as strings
func getFederatedClaimValues(claims map[string]interface{}, name string) []string {
	value, ok := claims[name]
	if !ok {
		parts := strings.Split(name, ".")
		for i := len(parts) - 1; i > 0; i-- {
			nested, ok := claims[strings.Join(parts[:i], ".")].(map[string]interface{})
			if !ok {
				continue
			}
			if values := getFederatedClaimValues(nested, strings.Join(parts[i:], ".")); len(values) > 0 {
				return values
			}
		}
		return nil
	}

	switch v := value.(type) {
	case nil:
		return nil
	case []interface{}:
		res := []string{}
		for _, item := range v {
			res = append(res, fmt.Sprintf("%v", item))
		}
		return res
	case string:
		return []string{v}
	case bool, float64, int, int64:
		return []string{fmt.Sprintf("%v", v)}
	default:
		data, _ := json.Marshal(v)
		return []string{string(data)}
	}
}

// getFederatedConditionError says which condition of the credential the claims don't meet, or "" when they meet all
func getFederatedConditionError(credential *FederatedCredential, claims map[string]interface{}) string {
	for _, condition := range credential.Conditions {
		condition = strings.TrimSpace(condition)
		if condition == "" {
			continue
		}
		name, pattern, ok := strings.Cut(condition, "=")
		if !ok {
			return fmt.Sprintf("the condition: %s is not in the form claim=pattern", condition)
		}
		name, pattern = strings.TrimSpace(name), strings.TrimSpace(pattern)
		isMet := false
		for _, value := range getFederatedClaimValues(claims, name) {
			if isFederatedSubjectMatched(pattern, value) {
				isMet = true
				break
			}
		}
		if !isMet {
			return fmt.Sprintf("the claim: %s of the token does not match: %s", name, pattern)
		}
	}
	return ""
}

func isFederatedAudienceMatched(application *Application, credential *FederatedCredential, audiences []string, host string) bool {
	expected := []string{credential.Audience}
	if credential.Audience == "" {
		_, originBackend := GetOriginFromHost(host)
		expected = []string{originBackend, fmt.Sprintf("%s/api/login/oauth/access_token", originBackend), application.ClientId}
		if issuer, err := GetOidcIssuerByApplication(host, application); err == nil && issuer != originBackend {
			expected = append(expected, issuer)
		}
	}

	for _, audience := range audiences {
		for _, item := range expected {
			if audience == item {
				return true
			}
		}
	}
	return false
}

// validateFederatedToken verifies a JWT against the federated credentials of the application.
// It returns a nil credential when the token is not a JWT of an issuer the application trusts,
// so that the caller can go on with its own checks; a token of a trusted issuer that fails
// verification is an error.
func validateFederatedToken(application *Application, tokenString string, host string) (*FederatedCredential, jwt.MapClaims, error) {
	if len(application.FederatedCredentials) == 0 || tokenString == "" {
		return nil, nil, nil
	}

	unverifiedClaims := jwt.MapClaims{}
	unverifiedToken, _, err := jwt.NewParser().ParseUnverified(tokenString, unverifiedClaims)
	if err != nil {
		return nil, nil, nil
	}

	issuer, _ := unverifiedClaims.GetIssuer()
	subject, _ := unverifiedClaims.GetSubject()
	if issuer == "" {
		return nil, nil, nil
	}

	var credential *FederatedCredential
	isIssuerTrusted := false
	conditionError := ""
	for _, item := range application.FederatedCredentials {
		if item == nil || item.Issuer != issuer {
			continue
		}
		isIssuerTrusted = true
		if !isFederatedSubjectMatched(item.Subject, subject) {
			continue
		}
		if reason := getFederatedConditionError(item, unverifiedClaims); reason != "" {
			conditionError = reason
			continue
		}
		credential = item
		break
	}
	if !isIssuerTrusted {
		return nil, nil, nil
	}
	if credential == nil && conditionError != "" {
		return nil, nil, fmt.Errorf("%s, so it is not trusted by application: [%s]", conditionError, application.GetId())
	}
	if credential == nil {
		return nil, nil, fmt.Errorf("the subject: %s of issuer: %s is not trusted by application: [%s]", subject, issuer, application.GetId())
	}

	kid, _ := unverifiedToken.Header["kid"].(string)
	key, err := getFederatedKey(credential, kid, isDynamicClient(application))
	if err != nil {
		return nil, nil, err
	}

	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		return key, nil
	}, jwt.WithValidMethods(federatedSigningMethods), jwt.WithIssuer(credential.Issuer), jwt.WithExpirationRequired(), jwt.WithLeeway(federatedTokenLeeway))
	if err != nil {
		return nil, nil, err
	}

	audiences, err := claims.GetAudience()
	if err != nil {
		return nil, nil, err
	}
	if !isFederatedAudienceMatched(application, credential, audiences, host) {
		return nil, nil, fmt.Errorf("the audience: %v of the token is not accepted by application: [%s]", []string(audiences), application.GetId())
	}

	return credential, claims, nil
}

// getFederatedUser maps a verified federated token to a user of the application. An empty mapping
// returns no user: the token then stands for the application itself, as in client_credentials.
// "{claim}" takes the user from a claim of the token, e.g. "{email}".
func getFederatedUser(application *Application, credential *FederatedCredential, claims jwt.MapClaims) (*User, *TokenError, error) {
	username := credential.User
	if username == "" {
		return nil, nil, nil
	}

	if strings.HasPrefix(username, "{") && strings.HasSuffix(username, "}") {
		claimName := username[1 : len(username)-1]
		username, _ = claims[claimName].(string)
		if username == "" {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: fmt.Sprintf("the token has no claim: %s to map to a user", claimName),
			}, nil
		}
	}

	user, err := GetUserByFieldsForSharedApp(application, application.Organization, username)
	if err != nil {
		return nil, nil, err
	}
	if user == nil && credential.AutoSignup && !application.IsShared {
		return addFederatedUser(application, username, claims)
	}
	if user == nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("the user: %s mapped from the token does not exist", username),
		}, nil
	}
	return user, nil, nil
}

func isFederatedUsernameValid(username string) bool {
	if util.ReUserName.MatchString(username) {
		return true
	}
	address, err := mail.ParseAddress(username)
	return err == nil && address.Address == username
}

// addFederatedUser creates the user on its first sign-in with a token of the trusted issuer. A concurrent
// first sign-in that created the same user first is taken as it is, so the same subject never makes two users.
func addFederatedUser(application *Application, username string, claims jwt.MapClaims) (*User, *TokenError, error) {
	if conf.GetConfigBool("isUsernameLowered") {
		username = strings.ToLower(username)
	}
	username = strings.TrimSpace(username)
	if !isFederatedUsernameValid(username) {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("the user: %s mapped from the token is not a valid username", username),
		}, nil
	}

	organization, err := GetOrganization(util.GetId("admin", application.Organization))
	if err != nil {
		return nil, nil, err
	}
	if organization == nil {
		return nil, nil, fmt.Errorf("the organization: %s does not exist", application.Organization)
	}

	initScore, err := organization.GetInitScore()
	if err != nil {
		return nil, nil, err
	}

	displayName, _ := claims["name"].(string)
	if displayName == "" {
		displayName = username
	}
	email, _ := claims["email"].(string)
	emailVerified, _ := claims["email_verified"].(bool)
	avatar, _ := claims["picture"].(string)

	user := &User{
		Owner:             application.Organization,
		Name:              username,
		CreatedTime:       util.GetCurrentTime(),
		Type:              "normal-user",
		DisplayName:       displayName,
		Avatar:            avatar,
		Address:           []string{},
		Email:             strings.ToLower(email),
		EmailVerified:     emailVerified,
		Score:             initScore,
		SignupApplication: application.Name,
		Properties:        map[string]string{},
		RegisterType:      "Application Signup",
		RegisterSource:    fmt.Sprintf("%s/%s", application.Organization, application.Name),
	}
	if application.DefaultGroup != "" {
		user.Groups = []string{application.DefaultGroup}
	}
	if application.DefaultTag != "" {
		user.Tag = application.DefaultTag
	}
	application.ApplySignupApproval(user)

	affected, addErr := AddUser(user, "en")
	if addErr != nil || !affected {
		existedUser, err := GetUserByFields(application.Organization, username)
		if err != nil {
			return nil, nil, err
		}
		if existedUser != nil {
			return existedUser, nil, nil
		}
		if addErr != nil {
			return nil, nil, addErr
		}
		return nil, nil, fmt.Errorf("failed to add user: %s", user.GetId())
	}

	err = AddUserToOriginalDatabase(user)
	if err != nil {
		return nil, nil, err
	}
	return user, nil, nil
}

// FederatedTokenTest is what Casdoor would do with an external token, for an administrator checking the federated
// credentials of an application without signing anyone in
type FederatedTokenTest struct {
	Issuer   string                 `json:"issuer"`
	Subject  string                 `json:"subject"`
	Audience []string               `json:"audience"`
	Claims   map[string]interface{} `json:"claims"`
	// Row is the 1-based row of the federated credential that accepts the token, 0 for none
	Row   int    `json:"row"`
	User  string `json:"user"`
	Error string `json:"error"`
	Note  string `json:"note"`
}

// TestFederatedToken verifies a token against the federated credentials of the application, and tells which row
// accepts it and which user it stands for. It never creates a user.
func TestFederatedToken(application *Application, tokenString string, host string) *FederatedTokenTest {
	res := &FederatedTokenTest{}
	unverifiedClaims := jwt.MapClaims{}
	_, _, err := jwt.NewParser().ParseUnverified(strings.TrimSpace(tokenString), unverifiedClaims)
	if err != nil {
		res.Error = fmt.Sprintf("the token is not a JWT: %s", err.Error())
		return res
	}
	res.Claims = unverifiedClaims
	res.Issuer, _ = unverifiedClaims.GetIssuer()
	res.Subject, _ = unverifiedClaims.GetSubject()
	res.Audience, _ = unverifiedClaims.GetAudience()

	credential, claims, err := validateFederatedToken(application, strings.TrimSpace(tokenString), host)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if credential == nil {
		res.Error = fmt.Sprintf("no federated credential of the application trusts the issuer: %s", res.Issuer)
		return res
	}
	for i, item := range application.FederatedCredentials {
		if item == credential {
			res.Row = i + 1
		}
	}

	username := credential.User
	if username == "" {
		res.User = application.GetId()
		return res
	}
	if strings.HasPrefix(username, "{") && strings.HasSuffix(username, "}") {
		username, _ = claims[username[1:len(username)-1]].(string)
		if username == "" {
			res.Error = fmt.Sprintf("the token has no claim: %s to map to a user", credential.User)
			return res
		}
	}
	user, err := GetUserByFieldsForSharedApp(application, application.Organization, username)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if user != nil {
		res.User = user.GetId()
	} else if credential.AutoSignup && !application.IsShared {
		res.User = util.GetId(application.Organization, username)
		res.Note = fmt.Sprintf("the user: %s does not exist yet, it is created on the first exchange", username)
	} else {
		res.Error = fmt.Sprintf("the user: %s mapped from the token does not exist", username)
	}
	return res
}
