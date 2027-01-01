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
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/casdoor/casdoor/util"
)

var (
	webhookClient = &http.Client{Timeout: 30 * time.Second}
	// only global admins manage the webhooks of "built-in", the ones of other organizations, and all of them on a
	// hosted instance, must not reach the intranet, as their responses are readable by the org admins
	webhookInternetOnlyClient = util.NewInternetOnlyHttpClient(30 * time.Second)
)

func sendWebhook(webhook *Webhook, record *Record, extendedUser *User) (int, string, error) {
	client := webhookClient
	if !IsIntranetTrusted(webhook.Organization) {
		client = webhookInternetOnlyClient
	}
	userMap := make(map[string]interface{})
	var body io.Reader

	if webhook.TokenFields != nil && len(webhook.TokenFields) > 0 && extendedUser != nil {
		userValue := reflect.ValueOf(extendedUser).Elem()

		for _, field := range webhook.TokenFields {
			userField := userValue.FieldByName(field)
			if userField.IsValid() {
				newfield := util.SnakeToCamel(util.CamelToSnakeCase(field))
				userMap[newfield] = userField.Interface()
			}
		}

		type RecordEx struct {
			Record
			ExtendedUser map[string]interface{} `json:"extendedUser"`
		}

		recordEx := &RecordEx{
			Record:       *record,
			ExtendedUser: userMap,
		}

		body = strings.NewReader(util.StructToJson(recordEx))
	} else {
		type RecordEx struct {
			Record
			ExtendedUser interface{} `xorm:"-" json:"extendedUser,omitempty"`
		}
		recordEx := &RecordEx{Record: *record}
		if extendedUser != nil {
			recordEx.ExtendedUser = extendedUser
		} else if webhook.IsUserExtended {
			// a receiver that asked for the user expects an object, also for a failed sign-in that has no user
			recordEx.ExtendedUser = map[string]interface{}{}
		}

		body = strings.NewReader(util.StructToJson(recordEx))
	}

	req, err := http.NewRequest(webhook.Method, webhook.Url, body)
	if err != nil {
		return 0, "", err
	}

	req.Header.Set("Content-Type", webhook.ContentType)

	for _, header := range webhook.Headers {
		req.Header.Set(header.Name, header.Value)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}

	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(bodyBytes), err
}
