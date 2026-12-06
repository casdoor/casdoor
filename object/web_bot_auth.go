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
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// Web Bot Auth: an agent signs its HTTP requests with HTTP Message Signatures (RFC 9421), and names in the
// Signature-Agent header where the key is published. A website, or the WAF in front of it, then tells a real agent
// from a crawler that only claims to be one. Casdoor keeps the Ed25519 key of each agent, publishes the public keys at
// /.well-known/http-message-signatures-directory, and signs requests for agents that don't hold the key themselves.

const (
	WebBotAuthDirectoryPath      = "/.well-known/http-message-signatures-directory"
	WebBotAuthDirectoryMediaType = "application/http-message-signatures-directory+json"

	webBotAuthTag          = "web-bot-auth"
	webBotAuthDirectoryTag = "http-message-signatures-directory"
	webBotAuthLabel        = "sig1"
	// the draft recommends signatures that last at most a day
	webBotAuthMaxExpiresIn     = 24 * 60 * 60
	webBotAuthDefaultExpiresIn = 5 * 60
	// the directory response carries one signature for each key, the headers of a larger one would be too big
	webBotAuthMaxDirectorySignatures = 100
)

// WebBotAuthSignature is the headers that an agent adds to its request
type WebBotAuthSignature struct {
	SignatureAgent string `json:"Signature-Agent"`
	SignatureInput string `json:"Signature-Input"`
	Signature      string `json:"Signature"`
}

func getApplicationClientId(application *Application) string {
	if application == nil {
		return ""
	}
	return application.ClientId
}

// prepareAgent checks an agent before it is saved, and creates its Web Bot Auth key when it is turned on without one
func prepareAgent(agent *Agent) error {
	if agent.ExpireTime != "" {
		if _, err := time.Parse(time.RFC3339, agent.ExpireTime); err != nil {
			return fmt.Errorf("the expire time of the agent must be in RFC 3339 format, e.g. 2027-01-01T00:00:00Z: %s", agent.ExpireTime)
		}
	}
	if err := checkAgentA2a(agent); err != nil {
		return err
	}

	agent.WebBotAuthKey = strings.TrimSpace(agent.WebBotAuthKey)
	if agent.EnableWebBotAuth && agent.WebBotAuthKey == "" {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return err
		}
		agent.WebBotAuthKey = base64.RawURLEncoding.EncodeToString(seed)
	}
	agent.WebBotAuthKeyId = ""
	if agent.WebBotAuthKey != "" {
		privateKey, err := agent.getWebBotAuthPrivateKey()
		if err != nil {
			return err
		}
		agent.WebBotAuthKeyId = getEd25519Thumbprint(privateKey.Public().(ed25519.PublicKey))
	}
	return nil
}

// getWebBotAuthPrivateKey reads the key of the agent: the base64url seed of an Ed25519 key, the "d" of its JWK
func (agent *Agent) getWebBotAuthPrivateKey() (ed25519.PrivateKey, error) {
	seed, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(agent.WebBotAuthKey, "="))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("the Web Bot Auth key of the agent: %s must be the base64url seed of an Ed25519 key, 32 bytes", agent.GetId())
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// getEd25519Thumbprint is the JWK SHA-256 thumbprint (RFC 7638, RFC 8037 appendix A.3) that Web Bot Auth uses as keyid
func getEd25519Thumbprint(publicKey ed25519.PublicKey) string {
	x := base64.RawURLEncoding.EncodeToString(publicKey)
	hash := sha256.Sum256([]byte(fmt.Sprintf(`{"crv":"Ed25519","kty":"OKP","x":"%s"}`, x)))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

// GetWebBotAuthJwk returns the public JWK of the agent's key, and its private JWK when withPrivate is set
func (agent *Agent) GetWebBotAuthJwk(withPrivate bool) (map[string]interface{}, error) {
	privateKey, err := agent.getWebBotAuthPrivateKey()
	if err != nil {
		return nil, err
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	jwk := map[string]interface{}{
		"kty": "OKP",
		"crv": "Ed25519",
		"kid": getEd25519Thumbprint(publicKey),
		"x":   base64.RawURLEncoding.EncodeToString(publicKey),
		"use": "sig",
	}
	if withPrivate {
		jwk["d"] = base64.RawURLEncoding.EncodeToString(privateKey.Seed())
	}
	return jwk, nil
}

// GetWebBotAuthAgents returns the active agents whose keys Casdoor publishes
func GetWebBotAuthAgents() ([]*Agent, error) {
	agents := []*Agent{}
	err := ormer.Engine.Where("enable_web_bot_auth = ? and web_bot_auth_key <> ?", true, "").Asc("created_time").Find(&agents)
	if err != nil {
		return nil, err
	}
	res := []*Agent{}
	for _, agent := range agents {
		if agent.GetInactiveReason() == "" {
			res = append(res, agent)
		}
	}
	return res, nil
}

// GetWebBotAuthSignatureAgent is the Signature-Agent of the agents of this Casdoor: its origin, where verifiers find
// the directory at the well-known path
func GetWebBotAuthSignatureAgent(host string) string {
	_, originBackend := GetOriginFromHost(host)
	return originBackend
}

// getHttpAuthority is the @authority component of RFC 9421: the host in lowercase, without the default port
func getHttpAuthority(scheme string, host string) string {
	host = strings.ToLower(host)
	if hostname, port, err := net.SplitHostPort(host); err == nil {
		if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
			return hostname
		}
	}
	return host
}

func quoteSfString(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// signHttpMessage signs a signature base of RFC 9421 with the key, and returns the Signature-Input and Signature
// members of the label
func signHttpMessage(privateKey ed25519.PrivateKey, label string, components []string, values []string, params string) (string, string) {
	lines := []string{}
	for i, component := range components {
		lines = append(lines, fmt.Sprintf("%s: %s", component, values[i]))
	}
	signatureParams := fmt.Sprintf("(%s)%s", strings.Join(components, " "), params)
	lines = append(lines, fmt.Sprintf(`"@signature-params": %s`, signatureParams))
	signature := ed25519.Sign(privateKey, []byte(strings.Join(lines, "\n")))
	return fmt.Sprintf("%s=%s", label, signatureParams), fmt.Sprintf("%s=:%s:", label, base64.StdEncoding.EncodeToString(signature))
}

// SignWebBotAuthRequest signs a request of the agent to targetUrl: the signature covers @authority and the
// Signature-Agent header, as the Web Bot Auth draft asks, and lasts expiresIn seconds
func SignWebBotAuthRequest(agent *Agent, targetUrl string, expiresIn int, host string) (*WebBotAuthSignature, error) {
	if !agent.EnableWebBotAuth || agent.WebBotAuthKey == "" {
		return nil, fmt.Errorf("Web Bot Auth is not turned on for the agent: %s", agent.GetId())
	}
	if reason := agent.GetInactiveReason(); reason != "" {
		return nil, fmt.Errorf("%s", reason)
	}
	target, err := url.Parse(targetUrl)
	if err != nil || target.Host == "" || (target.Scheme != "https" && target.Scheme != "http") {
		return nil, fmt.Errorf("url must be the absolute http or https URL of the request: %s", targetUrl)
	}
	if expiresIn <= 0 {
		expiresIn = webBotAuthDefaultExpiresIn
	}
	if expiresIn > webBotAuthMaxExpiresIn {
		return nil, fmt.Errorf("expiresIn can be at most %d seconds", webBotAuthMaxExpiresIn)
	}

	privateKey, err := agent.getWebBotAuthPrivateKey()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 64)
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}

	signatureAgent := quoteSfString(GetWebBotAuthSignatureAgent(host))
	now := time.Now().Unix()
	params := fmt.Sprintf(`;created=%d;expires=%d;keyid="%s";alg="ed25519";nonce="%s";tag="%s"`,
		now, now+int64(expiresIn), agent.WebBotAuthKeyId, base64.RawURLEncoding.EncodeToString(nonce), webBotAuthTag)
	components := []string{`"@authority"`, fmt.Sprintf(`"signature-agent";key="%s"`, webBotAuthLabel)}
	values := []string{getHttpAuthority(target.Scheme, target.Host), signatureAgent}
	signatureInput, signature := signHttpMessage(privateKey, webBotAuthLabel, components, values, params)

	return &WebBotAuthSignature{
		SignatureAgent: fmt.Sprintf("%s=%s", webBotAuthLabel, signatureAgent),
		SignatureInput: signatureInput,
		Signature:      signature,
	}, nil
}

// GetWebBotAuthDirectory returns the directory of the keys, and the Signature-Input and Signature headers of its
// response: one signature with each key over the @authority of the request, so that a verifier can tell the keys
// belong to this directory
func GetWebBotAuthDirectory(scheme string, host string) (map[string]interface{}, string, string, error) {
	agents, err := GetWebBotAuthAgents()
	if err != nil {
		return nil, "", "", err
	}

	keys := []interface{}{}
	signatureInputs := []string{}
	signatures := []string{}
	seen := map[string]bool{}
	now := time.Now().Unix()
	for _, agent := range agents {
		jwk, err := agent.GetWebBotAuthJwk(false)
		if err != nil {
			continue
		}
		kid, _ := jwk["kid"].(string)
		if seen[kid] {
			continue
		}
		seen[kid] = true
		keys = append(keys, jwk)

		if len(signatures) >= webBotAuthMaxDirectorySignatures {
			continue
		}
		privateKey, err := agent.getWebBotAuthPrivateKey()
		if err != nil {
			continue
		}
		label := fmt.Sprintf("sig%d", len(signatures)+1)
		params := fmt.Sprintf(`;created=%d;expires=%d;keyid="%s";alg="ed25519";tag="%s"`, now, now+webBotAuthMaxExpiresIn, kid, webBotAuthDirectoryTag)
		signatureInput, signature := signHttpMessage(privateKey, label, []string{`"@authority";req`}, []string{getHttpAuthority(scheme, host)}, params)
		signatureInputs = append(signatureInputs, signatureInput)
		signatures = append(signatures, signature)
	}

	return map[string]interface{}{"keys": keys}, strings.Join(signatureInputs, ", "), strings.Join(signatures, ", "), nil
}
