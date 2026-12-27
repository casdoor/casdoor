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
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/util"
)

// MagicLink is a one-time sign-in link that was mailed to an email address. Only the
// hash of the token is stored, so the link in the mailbox is the only copy of the
// secret, and only the hash of the sign-in session's secret, which ties the link to
// the browser that asked for it.
type MagicLink struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`

	Application string `xorm:"varchar(100) notnull" json:"application"`
	Email       string `xorm:"varchar(100) index notnull" json:"email"`
	RemoteAddr  string `xorm:"varchar(100)" json:"remoteAddr"`
	SigninPath  string `xorm:"varchar(1000)" json:"-"`
	TokenHash   string `xorm:"varchar(100) index notnull" json:"-"`
	SessionHash string `xorm:"varchar(100) notnull" json:"-"`
	CodeHash    string `xorm:"varchar(100)" json:"-"`
	FailedTimes int    `xorm:"notnull default 0" json:"failedTimes"`
	Time        int64  `xorm:"notnull" json:"time"`
	IsUsed      bool   `xorm:"notnull" json:"isUsed"`
}

// MagicLinkCodeMaxFailedTimes is how many wrong codes a link takes before it is spent.
const MagicLinkCodeMaxFailedTimes = 5

// MagicLinkUrlPrefix is the short path mailed in a link, "/m/<token>". The sign-in page
// the link returns to is kept with the link instead of being spelled out in the mail.
const MagicLinkUrlPrefix = "/m/"

func generateMagicLinkToken() (string, error) {
	bytes := make([]byte, 16)
	_, err := rand.Read(bytes)
	if err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func HashMagicLinkSecret(secret string) string {
	hash := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(hash[:])
}

// GetMagicLinkCode is the 6-digit code mailed with a link. It is derived from the link's
// token, so whoever opens the link in another browser can be shown the code to type
// into the browser that asked for it, which proves no more than the link itself does.
func GetMagicLinkCode(token string) string {
	hash := sha256.Sum256([]byte("magic-link-code:" + token))
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(hash[:4])%1000000)
}

func hashMagicLinkCode(name string, code string) string {
	return HashMagicLinkSecret(name + ":" + code)
}

func getMagicLinkTimeout() int64 {
	return conf.GetVerificationCodeTimeout()
}

func isLoopbackHost(host string) bool {
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}

	hostname = strings.ToLower(strings.Trim(hostname, "[]"))
	return hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1" || strings.HasSuffix(hostname, ".localhost")
}

// getTrustedOriginFrontend is the site a link mailed to a user may point at. It is never
// taken from the request's "Host" header alone: a forged header would mail the one-time
// token or code in the link to the attacker's own site, so without a configured origin
// only a loopback host, which nobody else can receive, is trusted.
func getTrustedOriginFrontend(host string) (string, bool) {
	if conf.GetConfigString("origin") == "" && conf.GetConfigString("originFrontend") == "" && !isLoopbackHost(host) {
		return "", false
	}

	originFrontend, _ := GetOriginFromHost(host)
	return originFrontend, true
}

func getMagicLinkOrigin(host string, lang string) (string, error) {
	originFrontend, ok := getTrustedOriginFrontend(host)
	if !ok {
		return "", errors.New(i18n.Translate(lang, "verification:please set \"origin\" in conf/app.conf to send magic links"))
	}

	return originFrontend, nil
}

// isValidSigninPath keeps the link on Casdoor's own sign-in pages, the path is the one
// the browser that asked for the link was on.
func isValidSigninPath(signinPath string) bool {
	if signinPath == "" || len(signinPath) > 1000 || strings.ContainsAny(signinPath, "#\\") {
		return false
	}

	signinUrl, err := url.ParseRequestURI(signinPath)
	if err != nil || signinUrl.Scheme != "" || signinUrl.Host != "" {
		return false
	}

	path := signinUrl.Path
	return path == "/login" || strings.HasPrefix(path, "/login/") || strings.HasPrefix(path, "/cas/")
}

func getMagicLinkSigninPath(signinPath string, application *Application) string {
	if !isValidSigninPath(signinPath) {
		return fmt.Sprintf("/login/%s", url.PathEscape(application.Name))
	}

	return signinPath
}

func getMagicLinkUrl(origin string, token string) string {
	return fmt.Sprintf("%s%s%s", strings.TrimSuffix(origin, "/"), MagicLinkUrlPrefix, token)
}

// GetMagicLinkRedirectPath is where the short link "/m/<token>" sends the browser: the
// sign-in page the link was asked from, carrying the token. It only looks the link up,
// the token is claimed when that page posts it, so a mail scanner opening the link
// first does not use it up.
func GetMagicLinkRedirectPath(token string) (string, error) {
	signinPath := "/login"
	if token != "" && len(token) <= 100 {
		magicLink := &MagicLink{TokenHash: HashMagicLinkSecret(token)}
		existed, err := ormer.Engine.Get(magicLink)
		if err != nil {
			return "", err
		}

		if existed {
			signinPath = magicLink.SigninPath
			if !isValidSigninPath(signinPath) {
				signinPath = fmt.Sprintf("/login/%s", url.PathEscape(magicLink.Application))
			}
		}
	}

	signinUrl, err := url.ParseRequestURI(signinPath)
	if err != nil {
		return "", err
	}

	query := signinUrl.Query()
	query.Set("magicLinkToken", token)
	signinUrl.RawQuery = query.Encode()
	return signinUrl.String(), nil
}

// getMagicLinkEmailTitle puts the code in the subject: with the same subject every time, Gmail folded each new mail
// under the first one, a user opened the link of a mail three days old, got "expired", and typed its code into the
// page that had just sent a new one (2026-12-16). Each mail now stands on its own, and the code shows in the
// notification.
func getMagicLinkEmailTitle(provider *Provider, organization *Organization, code string) string {
	// the provider's own title is the one of its verification code mail, it is only
	// meant for the link when the provider's content is written for the link too
	if provider.Title != "" && strings.Contains(provider.Content, "%link") {
		return strings.ReplaceAll(provider.Title, "%code", code)
	}

	name := organization.DisplayName
	if name == "" {
		name = organization.Name
	}
	return fmt.Sprintf("%s sign-in code: %s", name, code)
}

func getMagicLinkEmailContent(provider *Provider, magicLinkUrl string, code string, user *User) string {
	content := provider.Content
	if !strings.Contains(content, "%link") {
		content = getDefaultMagicLinkEmailContent()
	}

	content = strings.ReplaceAll(content, "<reset-link>", "")
	content = strings.ReplaceAll(content, "</reset-link>", "")
	content = strings.ReplaceAll(content, "%link", magicLinkUrl)
	content = strings.ReplaceAll(content, "%code", code)
	content = strings.ReplaceAll(content, "%expireTime", fmt.Sprintf("%d", getMagicLinkTimeout()))

	userString := "Hi"
	if user != nil {
		userString = user.GetFriendlyName()
	}
	return strings.Replace(content, "%{user.friendlyName}", userString, 1)
}

// getDefaultMagicLinkEmailContent is the mail an Email provider without a "%link" in
// its own content falls back to.
func getDefaultMagicLinkEmailContent() string {
	return `<p>You have requested a sign-in link at Casdoor.</p>
<p><a href="%link">Click here to sign in</a></p>
<p>Or open this link: %link</p>
<p>Reading this email on another device? Enter this code in the browser you asked for the link instead: <b>%code</b></p>
<p>The link and the code can only be used once, in the browser you asked for them, and expire in %expireTime minutes. If you did not request them, you can ignore this email.</p>`
}

// isAllowSendMagicLink throttles the links the same way IsAllowSend() throttles the
// verification codes, an issued link leaves no verification record of its own.
func isAllowSendMagicLink(application *Application, email string, remoteAddr string, lang string) error {
	resendTimeoutInSeconds := int64(60)
	if application != nil && application.CodeResendTimeout > 0 {
		resendTimeoutInSeconds = int64(application.CodeResendTimeout)
	}

	now := time.Now().Unix()
	for _, magicLink := range []*MagicLink{{Email: email}, {RemoteAddr: remoteAddr}} {
		if magicLink.Email == "" && magicLink.RemoteAddr == "" {
			continue
		}

		has, err := ormer.Engine.Desc("time").Get(magicLink)
		if err != nil {
			return err
		}

		if has && now-magicLink.Time < resendTimeoutInSeconds {
			return fmt.Errorf(i18n.Translate(lang, "verification:you can only send one code in %ds"), resendTimeoutInSeconds)
		}
	}

	return nil
}

func addMagicLink(organization *Organization, application *Application, email string, remoteAddr string, signinPath string, token string, sessionHash string) error {
	name := util.GenerateId()
	magicLink := &MagicLink{
		Owner:       organization.Name,
		Name:        name,
		CreatedTime: util.GetCurrentTime(),
		Application: application.Name,
		Email:       email,
		RemoteAddr:  remoteAddr,
		SigninPath:  signinPath,
		TokenHash:   HashMagicLinkSecret(token),
		SessionHash: sessionHash,
		CodeHash:    hashMagicLinkCode(name, GetMagicLinkCode(token)),
		Time:        time.Now().Unix(),
		IsUsed:      false,
	}

	_, err := ormer.Engine.Insert(magicLink)
	return err
}

// SendMagicLinkToEmail mails a one-time sign-in link. The link is bound to the browser
// that asked for it through sessionHash, so a link that leaves the mailbox is of no use
// anywhere else.
func SendMagicLinkToEmail(organization *Organization, user *User, provider *Provider, remoteAddr string, dest string, host string, signinPath string, application *Application, sessionHash string, lang string) error {
	origin, err := getMagicLinkOrigin(host, lang)
	if err != nil {
		return err
	}

	if sessionHash == "" {
		return errors.New(i18n.Translate(lang, "verification:Please open the magic link in the browser you requested it from"))
	}

	err = IsAllowSend(user, remoteAddr, provider.Category, application, lang)
	if err != nil {
		return err
	}

	err = isAllowSendMagicLink(application, dest, remoteAddr, lang)
	if err != nil {
		return err
	}

	token, err := generateMagicLinkToken()
	if err != nil {
		return err
	}

	// the link is stored before it is mailed, so it can be opened the moment it arrives
	err = addMagicLink(organization, application, dest, remoteAddr, getMagicLinkSigninPath(signinPath, application), token, sessionHash)
	if err != nil {
		return err
	}

	title := getMagicLinkEmailTitle(provider, organization, GetMagicLinkCode(token))
	content := getMagicLinkEmailContent(provider, getMagicLinkUrl(origin, token), GetMagicLinkCode(token), user)
	err = SendEmail(provider, title, content, []string{dest}, organization.DisplayName)
	if err != nil {
		// a link that was never mailed must not hold back the next attempt
		_, deleteErr := ormer.Engine.Where("token_hash = ?", HashMagicLinkSecret(token)).Delete(&MagicLink{})
		if deleteErr != nil {
			return deleteErr
		}
		return err
	}

	return nil
}

// ConsumeMagicLink claims a link for a single sign-in. The claim is one conditional
// UPDATE, so two requests carrying the same token cannot both win it.
func ConsumeMagicLink(token string, sessionHash string, application *Application, lang string) (*MagicLink, error) {
	if token == "" {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link is invalid"))
	}

	magicLink := &MagicLink{TokenHash: HashMagicLinkSecret(token)}
	existed, err := ormer.Engine.Get(magicLink)
	if err != nil {
		return nil, err
	}
	if !existed || magicLink.Application != application.Name || magicLink.Owner != application.Organization {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link is invalid"))
	}
	if magicLink.IsUsed || magicLink.FailedTimes >= MagicLinkCodeMaxFailedTimes {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link has already been used"))
	}
	if time.Now().Unix()-magicLink.Time > getMagicLinkTimeout()*60 {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link has expired"))
	}
	if sessionHash == "" || sessionHash != magicLink.SessionHash {
		return nil, fmt.Errorf(i18n.Translate(lang, "verification:This link was requested from another browser. Go back to that browser and enter the code: %s"), GetMagicLinkCode(token))
	}

	return claimMagicLink(magicLink, lang)
}

func claimMagicLink(magicLink *MagicLink, lang string) (*MagicLink, error) {
	affected, err := ormer.Engine.Where("token_hash = ?", magicLink.TokenHash).And("is_used = ?", false).Cols("is_used").Update(&MagicLink{IsUsed: true})
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link has already been used"))
	}

	magicLink.IsUsed = true
	return magicLink, nil
}

// ConsumeMagicLinkCode claims the latest link mailed to the address with the code typed
// into the browser that asked for it, for a mail read on another device. Every wrong code
// counts against the link, which is spent after MagicLinkCodeMaxFailedTimes of them.
func ConsumeMagicLinkCode(email string, code string, sessionHash string, application *Application, lang string) (*MagicLink, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	code = strings.TrimSpace(code)
	if email == "" || code == "" || sessionHash == "" {
		return nil, errors.New(i18n.Translate(lang, "verification:Wrong verification code!"))
	}

	magicLink := &MagicLink{}
	existed, err := ormer.Engine.Where("owner = ? and application = ? and session_hash = ? and lower(email) = ?", application.Organization, application.Name, sessionHash, email).Desc("time").Get(magicLink)
	if err != nil {
		return nil, err
	}
	if !existed || magicLink.CodeHash == "" {
		return nil, errors.New(i18n.Translate(lang, "verification:Wrong verification code!"))
	}
	if magicLink.IsUsed || magicLink.FailedTimes >= MagicLinkCodeMaxFailedTimes {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link has already been used"))
	}
	if time.Now().Unix()-magicLink.Time > getMagicLinkTimeout()*60 {
		return nil, errors.New(i18n.Translate(lang, "verification:The magic link has expired"))
	}

	if hashMagicLinkCode(magicLink.Name, code) != magicLink.CodeHash {
		// the code of an earlier mail to this browser: told so, and not counted against the latest link. A user typed
		// the code of the mail before into the page that had just sent a new one and was only told it was wrong
		// (2026-12-16)
		if isOlderMagicLinkCode(magicLink, code) {
			return nil, fmt.Errorf(i18n.Translate(lang, "verification:This code is from an earlier email, use the code in the latest one, sent %d minutes ago"), (time.Now().Unix()-magicLink.Time)/60)
		}
		_, err = ormer.Engine.Where("token_hash = ?", magicLink.TokenHash).Incr("failed_times").Update(&MagicLink{})
		if err != nil {
			return nil, err
		}
		return nil, errors.New(i18n.Translate(lang, "verification:Wrong verification code!"))
	}

	return claimMagicLink(magicLink, lang)
}

// isOlderMagicLinkCode tells whether the code is the one of an earlier link mailed to the same address for the same
// browser as the latest one
func isOlderMagicLinkCode(latest *MagicLink, code string) bool {
	links := []*MagicLink{}
	err := ormer.Engine.Where("owner = ? and application = ? and session_hash = ? and lower(email) = ? and name <> ?", latest.Owner, latest.Application, latest.SessionHash, strings.ToLower(latest.Email), latest.Name).Desc("time").Limit(10).Find(&links)
	if err != nil {
		return false
	}
	for _, link := range links {
		if link.CodeHash != "" && hashMagicLinkCode(link.Name, code) == link.CodeHash {
			return true
		}
	}
	return false
}

// GetMagicLinkEmail returns the address a link was mailed to, whether or not it can still be used, "" for a token
// that is no link of the application
func GetMagicLinkEmail(token string, application *Application) string {
	if token == "" {
		return ""
	}
	magicLink := &MagicLink{TokenHash: HashMagicLinkSecret(token)}
	existed, err := ormer.Engine.Get(magicLink)
	if err != nil || !existed || magicLink.Application != application.Name || magicLink.Owner != application.Organization {
		return ""
	}
	return magicLink.Email
}

// CheckMagicLinkSignup rejects a magic link signup for an application that asks the
// signup page for more than the link itself can answer.
func CheckMagicLinkSignup(application *Application, lang string) error {
	if !application.IsSelfSignupEnabled() || !application.IsSignupAllowedFor(application.Organization) {
		return errors.New(i18n.Translate(lang, "account:The application does not allow to sign up new account"))
	}

	for _, signupItem := range application.SignupItems {
		if signupItem == nil || !signupItem.Required {
			continue
		}

		switch signupItem.Name {
		case "ID", "Logo", "Username", "Display name", "Email", "Password", "Confirm password", "Agreement", "Invitation code", "Signup button", "Providers":
			continue
		default:
			return fmt.Errorf(i18n.Translate(lang, "verification:The signup item: %s is required, so the magic link cannot sign up a new user"), signupItem.Name)
		}
	}

	return nil
}
