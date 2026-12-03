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

	params, err := getSmsParams(provider, content)
	if err != nil {
		return err
	}

	err = client.SendMessage(params, phoneNumbers...)
	return err
}

// getSmsParams builds the template parameters for a provider. Most providers take
// a single `code`; Tencent Cloud is positional (params["0"], params["1"], ...) and
// rejects a list whose length does not match the template, so it is the one place
// where the template shape has to be spelled out (Provider.TemplateParams).
//
// Supported logical names (in template order):
//   - code:    the verification code (or the message content)
//   - minutes: conf.GetVerificationCodeTimeout(), for templates that state validity
func getSmsParams(provider *Provider, content string) (map[string]string, error) {
	params := map[string]string{}
	if provider.Type == sender.TencentCloud {
		names := []string{"code"}
		if strings.TrimSpace(provider.TemplateParams) != "" {
			names = strings.Split(provider.TemplateParams, ",")
		}
		for i, name := range names {
			switch strings.TrimSpace(name) {
			case "code":
				params[strconv.Itoa(i)] = content
			case "minutes":
				params[strconv.Itoa(i)] = strconv.FormatInt(conf.GetVerificationCodeTimeout(), 10)
			default:
				return nil, fmt.Errorf("unsupported SMS template parameter %q (supported: code, minutes)", strings.TrimSpace(name))
			}
		}
		return params, nil
	}

	params["code"] = content
	if provider.Type == "Alibaba Cloud PNVS SMS" {
		params["min"] = strconv.FormatInt(conf.GetVerificationCodeTimeout(), 10)
	}
	return params, nil
}
