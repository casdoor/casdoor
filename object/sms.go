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
	"fmt"
	"strconv"
	"strings"

	"github.com/casdoor/casdoor/action"
	"github.com/casdoor/casdoor/conf"
	sender "github.com/casdoor/go-sms-sender"
)

func getSmsClient(provider *Provider) (sender.SmsClient, error) {
	var client sender.SmsClient
	var err error

	if provider.Type == sender.HuaweiCloud || provider.Type == sender.AzureACS {
		client, err = sender.NewSmsClient(provider.Type, provider.ClientId, provider.ClientSecret, provider.SignName, provider.TemplateCode, provider.ProviderUrl, provider.AppId)
	} else if provider.Type == "Custom HTTP SMS" {
		client, err = newHttpSmsClient(provider.Endpoint, provider.Method, provider.Title, provider.TemplateCode, provider.BodyTemplate, provider.HttpHeaders, provider.UserMapping, provider.IssuerUrl, provider.EnableProxy, getTenantHttpClient(provider))
	} else if provider.Type == "Alibaba Cloud PNVS SMS" {
		client, err = newPnvsSmsClient(provider.ClientId, provider.ClientSecret, provider.SignName, provider.TemplateCode, provider.RegionId)
	} else if provider.Type == TwilioVerify {
		client, err = newTwilioVerifyClient(provider)
	} else if provider.Type == ProviderTypePlugin {
		module, hosts, err := getActionModule(provider.Owner, provider.SubType)
		if err != nil {
			return nil, err
		}
		client = action.NewSmsClient(provider.SubType, module, hosts, provider.GetActionConfig())
	} else if provider.Type == sender.Twilio {
		// For Twilio, the message body is pre-formatted in SendSms using the template.
		// Pass "%s" as the template so go-sms-sender's fmt.Sprintf passes the content through unchanged.
		client, err = sender.NewSmsClient(provider.Type, provider.ClientId, provider.ClientSecret, provider.SignName, "%s", provider.AppId)
	} else {
		client, err = sender.NewSmsClient(provider.Type, provider.ClientId, provider.ClientSecret, provider.SignName, provider.TemplateCode, provider.AppId)
	}
	if err != nil {
		return nil, err
	}

	return client, nil
}

func SendSms(provider *Provider, content string, phoneNumbers ...string) error {
	client, err := getSmsClient(provider)
	if err != nil {
		return err
	}

	if provider.Type == sender.Twilio {
		if provider.AppId != "" {
			phoneNumbers = append([]string{provider.AppId}, phoneNumbers...)
		}
		// Pre-format the message body using the provider's template.
		// If the template contains "%s", substitute the code; otherwise use the content (code) directly.
		if strings.Contains(provider.TemplateCode, "%s") {
			content = strings.Replace(provider.TemplateCode, "%s", content, 1)
		}
	} else if provider.Type == sender.Aliyun || provider.Type == "Alibaba Cloud PNVS SMS" {
		for i, number := range phoneNumbers {
			phoneNumbers[i] = strings.TrimPrefix(number, "+86")
		}
	}

	minutes := strconv.FormatInt(conf.GetVerificationCodeTimeout(), 10)
	params := map[string]string{}
	if provider.Type == sender.TencentCloud {
		names, err := parseSmsTemplateParams(provider.TemplateParams)
		if err != nil {
			return err
		}
		for i, name := range names {
			if name == "minutes" {
				params[strconv.Itoa(i)] = minutes
			} else {
				params[strconv.Itoa(i)] = content
			}
		}
	} else {
		params["code"] = content
		if provider.Type == "Alibaba Cloud PNVS SMS" {
			params["min"] = minutes
		}
	}

	err = client.SendMessage(params, phoneNumbers...)
	return err
}

func parseSmsTemplateParams(templateParams string) ([]string, error) {
	names := []string{}
	for _, name := range strings.Split(strings.ReplaceAll(templateParams, "，", ","), ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if name != "code" && name != "minutes" {
			return nil, fmt.Errorf("unsupported SMS template parameter: %s, the supported parameters are code and minutes", name)
		}
		names = append(names, name)
	}

	if len(names) == 0 {
		names = []string{"code"}
	}
	return names, nil
}

func normalizeSmsTemplateParams(provider *Provider) error {
	if provider.Type != sender.TencentCloud || provider.TemplateParams == "" {
		return nil
	}

	names, err := parseSmsTemplateParams(provider.TemplateParams)
	if err != nil {
		return err
	}

	provider.TemplateParams = strings.Join(names, ",")
	return nil
}
