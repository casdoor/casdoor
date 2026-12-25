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
	"errors"
	"fmt"

	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Webhook struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`

	Organization string `xorm:"varchar(100) index" json:"organization"`

	// "" or "HTTP" sends an HTTP request to Url, "Email", "SMS" and "Notification" send Content with Provider instead
	Type      string   `xorm:"varchar(100)" json:"type"`
	Provider  string   `xorm:"varchar(100)" json:"provider"`
	Receivers []string `xorm:"varchar(1000)" json:"receivers"`
	Title     string   `xorm:"varchar(200)" json:"title"`
	Content   string   `xorm:"mediumtext" json:"content"`

	Url            string    `xorm:"varchar(200)" json:"url"`
	Method         string    `xorm:"varchar(100)" json:"method"`
	ContentType    string    `xorm:"varchar(100)" json:"contentType"`
	Headers        []*Header `xorm:"mediumtext" json:"headers"`
	Events         []string  `xorm:"varchar(1000)" json:"events"`
	TokenFields    []string  `xorm:"varchar(1000)" json:"tokenFields"`
	ObjectFields   []string  `xorm:"varchar(1000)" json:"objectFields"`
	IsUserExtended bool      `json:"isUserExtended"`
	SingleOrgOnly  bool      `json:"singleOrgOnly"`
	IsEnabled      bool      `json:"isEnabled"`

	// Retry configuration
	MaxRetries            int  `xorm:"int default 3" json:"maxRetries"`
	RetryInterval         int  `xorm:"int default 60" json:"retryInterval"` // seconds
	UseExponentialBackoff bool `json:"useExponentialBackoff"`
}

func GetWebhookCount(owner, organization, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&Webhook{Organization: organization})
}

func GetWebhooks(owner string, organization string) ([]*Webhook, error) {
	webhooks := []*Webhook{}
	err := ormer.Engine.Desc("created_time").Find(&webhooks, &Webhook{Owner: owner, Organization: organization})
	if err != nil {
		return webhooks, err
	}

	return webhooks, nil
}

// HasAnyWebhooks reports whether the database has at least one webhook configuration.
// Used to avoid running the webhook delivery worker when the feature is unused.
func HasAnyWebhooks() (bool, error) {
	count, err := ormer.Engine.Count(&Webhook{})
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func GetPaginationWebhooks(owner, organization string, offset, limit int, field, value, sortField, sortOrder string) ([]*Webhook, error) {
	webhooks := []*Webhook{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&webhooks, &Webhook{Organization: organization})
	if err != nil {
		return nil, err
	}

	return webhooks, nil
}

func getWebhooksByOrganization(organization string) ([]*Webhook, error) {
	webhooks := []*Webhook{}
	err := ormer.Engine.Desc("created_time").Find(&webhooks, &Webhook{Organization: organization})
	if err != nil {
		return webhooks, err
	}

	return webhooks, nil
}

func getWebhook(owner string, name string) (*Webhook, error) {
	if owner == "" || name == "" {
		return nil, nil
	}

	webhook := Webhook{Owner: owner, Name: name}
	existed, err := ormer.Engine.Get(&webhook)
	if err != nil {
		return &webhook, err
	}

	if existed {
		return &webhook, nil
	} else {
		return nil, nil
	}
}

func GetWebhook(id string) (*Webhook, error) {
	owner, name, err := util.GetOwnerAndNameFromIdWithError(id)
	if err != nil {
		return nil, err
	}
	return getWebhook(owner, name)
}

func GetWebhookByOrganization(id string, organization string) (*Webhook, error) {
	webhook, err := GetWebhook(id)
	if err != nil {
		return nil, err
	}

	if webhook == nil || webhook.Organization != organization {
		return nil, nil
	}

	return webhook, nil
}

func UpdateWebhook(id string, webhook *Webhook, isGlobalAdmin bool, lang string) (bool, error) {
	owner, name, err := util.GetOwnerAndNameFromIdWithError(id)
	if err != nil {
		return false, err
	}
	w, err := getWebhook(owner, name)
	if err != nil {
		return false, err
	} else if w == nil {
		return false, nil
	} else if !isGlobalAdmin && w.Organization != webhook.Organization {
		return false, errors.New(i18n.Translate(lang, "auth:Unauthorized operation"))
	}

	affected, err := ormer.Engine.ID(core.PK{owner, name}).Where("organization = ?", w.Organization).AllCols().Update(webhook)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func AddWebhook(webhook *Webhook) (bool, error) {
	affected, err := ormer.Engine.Insert(webhook)
	if err != nil {
		return false, err
	}

	// the worker is only started at boot when a webhook already exists
	if affected != 0 {
		StartWebhookDeliveryWorker()
		NotifyCluster("webhook", webhook.GetId())
	}

	return affected != 0, nil
}

func DeleteWebhook(webhook *Webhook) (bool, error) {
	affected, err := ormer.Engine.ID(core.PK{webhook.Owner, webhook.Name}).Where("organization = ?", webhook.Organization).Delete(&Webhook{})
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func (p *Webhook) GetId() string {
	return fmt.Sprintf("%s/%s", p.Owner, p.Name)
}
