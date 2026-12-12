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
	"html"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/beego/beego/v2/core/logs"
	"github.com/casdoor/casdoor/action"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

const (
	// the Marketplace plugins installed when a user verifies before the organization has an ID verification provider
	IdvIntegrationMainland = "tencent-idcard-verification"
	IdvIntegrationGlobal   = "stripe-identity"

	// a verification on the service's own page that the user hasn't come back from, as "<provider ID>|<session>"
	idvSessionProperty = "idvSession"
)

var (
	mainlandIdCardRegex = regexp.MustCompile(`^\d{17}[\dXx]$`)
	idvInstallMutex     sync.Mutex
	idvNotifiedTimes    sync.Map
)

// IdvOutcome is where a verification stands: "verified", "redirect" to the service's page at RedirectUrl, or "pending"
// while the service is still deciding
type IdvOutcome struct {
	Status      string `json:"status"`
	RedirectUrl string `json:"redirectUrl,omitempty"`
}

// IdvUnavailableError means no user can verify until an administrator finishes the ID verification provider
type IdvUnavailableError struct {
	Provider      string `json:"provider"`
	IntegrationId string `json:"integrationId"`
	Installed     bool   `json:"installed"`
	Cause         string `json:"cause"`
}

func (e *IdvUnavailableError) Error() string {
	return e.Cause
}

// GetSuggestedIdvIntegration is the plugin for the user's ID: a check against the national database for an ID card of
// mainland China, a document and selfie check for any other ID
func GetSuggestedIdvIntegration(user *User) string {
	if user.IdCardType == "ID card" && mainlandIdCardRegex.MatchString(user.IdCard) {
		return IdvIntegrationMainland
	}
	return IdvIntegrationGlobal
}

// the plugins that only check IDs of mainland China
var mainlandOnlyIdvIntegrations = []string{IdvIntegrationMainland, "tencent-phone-verification"}

func getIdvIntegrationId(provider *Provider) (string, error) {
	if provider.Type != ProviderTypePlugin || provider.SubType == "" {
		return "", nil
	}
	integration, err := getIntegration(provider.Owner, provider.SubType)
	if err != nil || integration == nil {
		return "", err
	}
	return integration.IntegrationId, nil
}

// GetApplicationIdvProvider returns the ID verification provider of the application for the user: the plugin suited
// to the user's ID if the application has it, otherwise the first one, and nil when it has none or only plugins that
// cannot check the user's ID
func GetApplicationIdvProvider(application *Application, user *User) (*Provider, error) {
	suggested := GetSuggestedIdvIntegration(user)
	var first *Provider
	canCheck := false
	for _, item := range application.Providers {
		if item.Provider == nil || item.Provider.Category != "ID Verification" {
			continue
		}
		provider, err := getProvider(item.Provider.Owner, item.Provider.Name)
		if err != nil {
			return nil, err
		}
		if provider == nil {
			continue
		}
		integrationId, err := getIdvIntegrationId(provider)
		if err != nil {
			return nil, err
		}
		if integrationId == suggested {
			return provider, nil
		}
		if first == nil {
			first = provider
		}
		if suggested != IdvIntegrationGlobal || !util.InSlice(mainlandOnlyIdvIntegrations, integrationId) {
			canCheck = true
		}
	}
	if !canCheck {
		return nil, nil
	}
	return first, nil
}

func getFreeIdvProviderName(integrationId string, owner string) (string, error) {
	candidates := []string{integrationId, fmt.Sprintf("%s-%s", integrationId, owner), fmt.Sprintf("%s-%s", integrationId, util.GenerateId()[:8])}
	for _, name := range candidates {
		if !installNameRegex.MatchString(name) {
			continue
		}
		existed, err := ormer.Engine.Get(&Provider{Name: name})
		if err != nil {
			return "", err
		}
		if !existed {
			return name, nil
		}
	}
	return "", fmt.Errorf("no free name for the provider of %s", integrationId)
}

// InstallIdvProvider adds the ID verification plugin suited to the user's ID to the application, installing it from the
// Marketplace into the application's organization if it isn't there yet. The provider still needs its keys
func InstallIdvProvider(application *Application, user *User, host string, lang string) (*Provider, bool, error) {
	idvInstallMutex.Lock()
	defer idvInstallMutex.Unlock()

	integrationId := GetSuggestedIdvIntegration(user)
	owner := application.Organization
	integrations, err := GetIntegrations(owner)
	if err != nil {
		return nil, false, err
	}

	var provider *Provider
	for _, integration := range integrations {
		if integration.IntegrationId == integrationId && integration.Provider != "" {
			provider, err = getProvider(owner, integration.Provider)
			if err != nil {
				return nil, false, err
			}
			if provider != nil {
				break
			}
		}
	}

	installed := false
	if provider == nil {
		name, err := getFreeIdvProviderName(integrationId, owner)
		if err != nil {
			return nil, false, err
		}
		integration, err := InstallIntegration(&IntegrationInstallRequest{Owner: owner, Name: name, IntegrationId: integrationId}, false, host, lang)
		if err != nil {
			return nil, false, err
		}
		provider, err = getProvider(owner, integration.Provider)
		if err != nil {
			return nil, false, err
		}
		if provider == nil {
			return nil, false, fmt.Errorf("the plugin %s added no provider", integrationId)
		}
		installed = true
	}

	items := []*ProviderItem{}
	for _, item := range application.Providers {
		items = append(items, &ProviderItem{
			Owner: item.Owner, Name: item.Name, CanSignUp: item.CanSignUp, CanSignIn: item.CanSignIn, CanUnlink: item.CanUnlink,
			BindingRule: item.BindingRule, CountryCodes: item.CountryCodes, Prompted: item.Prompted, SignupGroup: item.SignupGroup,
			Rule: item.Rule, SkipMfa: item.SkipMfa, RequiredContact: item.RequiredContact,
		})
	}
	items = append(items, &ProviderItem{Name: provider.Name, CanUnlink: true})
	_, err = ormer.Engine.ID(core.PK{application.Owner, application.Name}).Cols("providers").Update(&Application{Providers: items})
	if err != nil {
		return nil, false, err
	}
	ClearProvisioningApplicationCache()
	return provider, installed, nil
}

func GetOrganizationAdminEmails(organization string) ([]string, error) {
	for _, owner := range []string{organization, "built-in"} {
		users := []*User{}
		err := ormer.Engine.Where("owner = ? and is_admin = ? and is_forbidden = ? and is_deleted = ? and email <> ''", owner, true, false, false).Find(&users)
		if err != nil {
			return nil, err
		}
		emails := []string{}
		for _, user := range users {
			emails = append(emails, user.Email)
		}
		if len(emails) > 0 {
			return emails, nil
		}
	}
	return nil, nil
}

// NotifyIdvAdmins emails the administrators of the organization, or the global administrators when it has none with an
// email, that a user could not verify, at most once a day for an organization
func NotifyIdvAdmins(organizationName string, user *User, e *IdvUnavailableError, host string, lang string) {
	if value, ok := idvNotifiedTimes.Load(organizationName); ok && time.Since(value.(time.Time)) < 24*time.Hour {
		return
	}
	idvNotifiedTimes.Store(organizationName, time.Now())

	go func() {
		organization, err := getOrganization("admin", organizationName)
		if err != nil || organization == nil {
			logs.Warn("failed to notify the admins about ID verification: the organization %s: %v", organizationName, err)
			return
		}
		emails, err := GetOrganizationAdminEmails(organizationName)
		if err != nil || len(emails) == 0 {
			logs.Warn("failed to notify the admins of %s about ID verification: no admin has an email: %v", organizationName, err)
			return
		}

		originFrontend, _ := GetOriginFromHost(host)
		link := originFrontend + "/providers"
		if e.Provider != "" {
			link = originFrontend + "/providers/" + e.Provider
		}
		userId := html.EscapeString(user.GetId())
		cause := html.EscapeString(e.Cause)
		var title, content string
		if strings.HasPrefix(lang, "zh") {
			title = "实名核验需要您处理"
			if e.Installed {
				content = fmt.Sprintf("<p>用户 %s 刚才做实名核验时，组织 %s 还没有身份核验提供商。Casdoor 已从商店装上插件 %s 并加到用户的应用里，填好它的密钥后用户就能完成核验。</p>", userId, html.EscapeString(organizationName), html.EscapeString(e.IntegrationId))
			} else {
				content = fmt.Sprintf("<p>用户 %s 刚才做实名核验时失败了：%s</p>", userId, cause)
			}
			content += fmt.Sprintf(`<p><a href="%s">打开身份核验提供商</a></p><p>同一个组织一天最多提醒一次。</p>`, html.EscapeString(link))
		} else {
			title = "ID verification needs your attention"
			if e.Installed {
				content = fmt.Sprintf("<p>The user %s just tried to verify their identity, but the organization %s had no ID verification provider. Casdoor installed the plugin %s from the Marketplace and added it to the user's application; fill in its keys and users can verify.</p>", userId, html.EscapeString(organizationName), html.EscapeString(e.IntegrationId))
			} else {
				content = fmt.Sprintf("<p>The user %s just failed to verify their identity: %s</p>", userId, cause)
			}
			content += fmt.Sprintf(`<p><a href="%s">Open the ID verification provider</a></p><p>Casdoor sends this at most once a day for an organization.</p>`, html.EscapeString(link))
		}

		err = SendOrganizationEmail(organization, title, content, emails)
		if err != nil {
			logs.Warn("failed to notify the admins of %s about ID verification: %v", organizationName, err)
		}
	}()
}

func setUserIdvSession(user *User, value string) error {
	if user.Properties == nil {
		user.Properties = map[string]string{}
	}
	if value == "" {
		if _, ok := user.Properties[idvSessionProperty]; !ok {
			return nil
		}
		delete(user.Properties, idvSessionProperty)
	} else {
		user.Properties[idvSessionProperty] = value
	}
	_, err := UpdateUser(user.GetId(), user, []string{"properties"}, false)
	return err
}

// VerifyUserIdentityWithPlugin checks the user's identity with an ID verification provider of type Plugin. A check on
// the service's own page first sends the user there, and the next call, after the user is back at returnUrl, gets the
// result. A mismatch returns the plugin's reason with a nil outcome
func VerifyUserIdentityWithPlugin(user *User, provider *Provider, returnUrl string) (*IdvOutcome, string, error) {
	if provider.SubType == "" {
		return nil, "", fmt.Errorf("choose the plugin of the provider: %s", provider.Name)
	}
	m, _, err := GetInstalledAction(provider.Owner, provider.SubType, "idv")
	if err != nil {
		return nil, "", err
	}

	req := &action.IdvRequest{
		IdCardType: user.IdCardType,
		IdCard:     user.IdCard,
		RealName:   user.RealName,
		Phone:      user.Phone,
		UserId:     user.GetId(),
		ReturnUrl:  returnUrl,
	}
	prefix := provider.GetId() + "|"
	if session := user.Properties[idvSessionProperty]; strings.HasPrefix(session, prefix) {
		req.SessionId = strings.TrimPrefix(session, prefix)
	}

	res, err := action.VerifyIdentity(m, provider.GetActionConfig(), req)
	if req.SessionId != "" && (err != nil || !res.Pending) {
		if clearErr := setUserIdvSession(user, ""); clearErr != nil {
			return nil, "", clearErr
		}
	}
	if err != nil {
		return nil, "", err
	}

	if res.RedirectUrl != "" && res.SessionId != "" {
		err = setUserIdvSession(user, prefix+res.SessionId)
		if err != nil {
			return nil, "", err
		}
		return &IdvOutcome{Status: "redirect", RedirectUrl: res.RedirectUrl}, "", nil
	}
	if res.Pending {
		return &IdvOutcome{Status: "pending"}, "", nil
	}
	if !res.Ok {
		return nil, res.Reason, nil
	}
	return &IdvOutcome{Status: "verified"}, "", nil
}
