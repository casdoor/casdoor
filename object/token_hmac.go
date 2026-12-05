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
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// getHmacSigningMethod returns the HMAC method an application signs its access, refresh, ID and logout tokens with,
// nil when it signs them with its cert. The key is the client secret (OpenID Connect Core 10.1), so the shared
// application of a URL client_id, a public client, never signs with HMAC
func getHmacSigningMethod(application *Application) *jwt.SigningMethodHMAC {
	if application == nil || (application.IsShared && IsClientIdMetadataUrl(application.ClientId)) {
		return nil
	}

	switch application.TokenSigningMethod {
	case "HS256":
		return jwt.SigningMethodHS256
	case "HS384":
		return jwt.SigningMethodHS384
	case "HS512":
		return jwt.SigningMethodHS512
	}
	return nil
}

// getHmacKey returns a client secret as an HMAC key, RFC 7518 3.2 wants a key at least as long as the hash
func getHmacKey(method *jwt.SigningMethodHMAC, clientSecret string) ([]byte, error) {
	if len(clientSecret) < method.Hash.Size() {
		return nil, fmt.Errorf("the client secret must have at least %d characters to sign tokens with %s", method.Hash.Size(), method.Alg())
	}
	return []byte(clientSecret), nil
}

// getApplicationWithClientSecret returns an application with its client secret, which the application passed around
// to sign in has had masked
func getApplicationWithClientSecret(application *Application) (*Application, error) {
	if application.ClientSecret != "" && application.ClientSecret != "***" && application.PreviousClientSecret != "***" {
		return application, nil
	}

	storedApplication, err := GetApplication(application.GetId())
	if err != nil {
		return nil, err
	}
	if storedApplication == nil {
		return nil, fmt.Errorf("the application: %s does not exist", application.GetId())
	}
	return storedApplication, nil
}

// getAppTokenSigningMethod returns the signing method of the tokens an application uses itself
func getAppTokenSigningMethod(application *Application, signingApplication *Application) jwt.SigningMethod {
	if method := getHmacSigningMethod(application); method != nil {
		return method
	}
	return GetJwtSigningMethod(signingApplication)
}

// getAppTokenSigningKey returns the key of the tokens an application uses itself, its client secret or the private key of its cert
func getAppTokenSigningKey(method jwt.SigningMethod, application *Application, cert *Cert) (interface{}, error) {
	if hmacMethod, ok := method.(*jwt.SigningMethodHMAC); ok {
		application, err := getApplicationWithClientSecret(application)
		if err != nil {
			return nil, err
		}
		return getHmacKey(hmacMethod, application.ClientSecret)
	}
	return getJwtSigningKey(method, cert)
}

// setAppTokenKeyId adds the kid of the cert to a token signed with it, an HMAC token has no key in the JWKS
func setAppTokenKeyId(token *jwt.Token, cert *Cert) {
	if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
		token.Header["kid"] = cert.GetKeyId()
	}
}

// isHmacJwtToken tells whether a token is signed with HMAC, without verifying it
func isHmacJwtToken(tokenString string) bool {
	token, _, err := jwt.NewParser().ParseUnverified(tokenString, jwt.MapClaims{})
	if err != nil {
		return false
	}
	_, ok := token.Method.(*jwt.SigningMethodHMAC)
	return ok
}

// parseHmacJwtToken verifies an HMAC token of an application with its client secret, and until it expires the previous one
func parseHmacJwtToken(tokenString string, application *Application, claims jwt.Claims) (*jwt.Token, error) {
	method := getHmacSigningMethod(application)
	if method == nil {
		return nil, fmt.Errorf("the application: %s does not sign tokens with HMAC", application.GetId())
	}

	application, err := getApplicationWithClientSecret(application)
	if err != nil {
		return nil, err
	}

	secrets := []string{application.ClientSecret}
	if application.PreviousClientSecret != "" && application.PreviousClientSecret != "***" {
		if expireTime, err := time.Parse(time.RFC3339, application.PreviousClientSecretExpireTime); err == nil && time.Now().Before(expireTime) {
			secrets = append(secrets, application.PreviousClientSecret)
		}
	}

	for _, secret := range secrets {
		var key []byte
		key, err = getHmacKey(method, secret)
		if err != nil {
			continue
		}

		var token *jwt.Token
		token, err = jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
			return key, nil
		}, jwt.WithValidMethods([]string{method.Alg()}))
		if err == nil && token.Valid {
			return token, nil
		}
	}
	return nil, err
}
