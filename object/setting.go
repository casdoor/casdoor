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
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

const (
	settingOwner = "admin"
	settingName  = "setting-built-in"
)

// Setting is the single row (admin/setting-built-in) of the site-wide settings edited by global admins
type Setting struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`

	// 0 keeps the database/sql default
	DbMaxOpenConns    int `json:"dbMaxOpenConns"`
	DbMaxIdleConns    int `json:"dbMaxIdleConns"`
	DbConnMaxLifetime int `json:"dbConnMaxLifetime"`
	DbConnMaxIdleTime int `json:"dbConnMaxIdleTime"`

	// applies to the organizations that do not set their own record retention days, 0 keeps the records forever
	RecordRetentionDays int `json:"recordRetentionDays"`

	// shows the console's admins the links to Casdoor Cloud and the offers of the higher editions, off by default
	// for a self-hosted community edition; the demo sites always show them
	ShowCloudPromotion bool `json:"showCloudPromotion"`

	// a global (admin-owned) Email provider used by the applications that do not list an Email provider of their own
	DefaultEmailProvider string `xorm:"varchar(100)" json:"defaultEmailProvider"`

	// a global (admin-owned) Storage provider used by the applications that do not list a Storage provider of their own
	DefaultStorageProvider string `xorm:"varchar(100)" json:"defaultStorageProvider"`

	// the organization that a dynamic client registration without an organization goes to and that the discovery
	// documents at the origin root stand for, built-in when empty
	DcrDefaultOrganization string `xorm:"varchar(100)" json:"dcrDefaultOrganization"`

	// the elements (e.g. iframe, video) and the URL prefixes of the files they load that organization admins may use
	// in the custom HTML of applications, besides the built-in layout and text elements and file hosts
	CustomHtmlAllowedTags []string `xorm:"mediumtext" json:"customHtmlAllowedTags"`
	CustomHtmlAllowedUrls []string `xorm:"mediumtext" json:"customHtmlAllowedUrls"`

	// trusted HTML (scripts, styles, meta tags) put into the <head> of every page of every organization
	HeadHtml string `xorm:"mediumtext" json:"headHtml"`

	// identifies this Casdoor (its database) to the license server, generated once and never edited
	InstanceId string `xorm:"varchar(100)" json:"instanceId"`

	// the license the hosting provider keeps in the database of a hosted instance, used when the "license" config
	// item is empty and picked up within a minute of a change; never sent to or saved from the console
	License string `xorm:"mediumtext" json:"-"`
}

type headHtmlState struct {
	html        string
	updatedTime time.Time
}

var currentHeadHtml atomic.Pointer[headHtmlState]

// GetHeadHtml returns the head HTML of the global setting and when the setting was last saved
func GetHeadHtml() (string, time.Time) {
	state := currentHeadHtml.Load()
	if state == nil {
		return "", time.Time{}
	}
	return state.html, state.updatedTime
}

func GetSetting() (*Setting, error) {
	setting := Setting{Owner: settingOwner, Name: settingName}
	existed, err := ormer.Engine.Get(&setting)
	if err != nil {
		return nil, err
	}
	if !existed {
		return nil, nil
	}
	return &setting, nil
}

func UpdateSetting(setting *Setting) (bool, error) {
	oldSetting, err := GetSetting()
	if err != nil {
		return false, err
	}
	if oldSetting == nil {
		return false, nil
	}

	err = setting.check()
	if err != nil {
		return false, err
	}

	setting.Owner = settingOwner
	setting.Name = settingName
	setting.CreatedTime = oldSetting.CreatedTime
	setting.UpdatedTime = util.GetCurrentTime()
	setting.InstanceId = oldSetting.InstanceId
	setting.License = oldSetting.License

	affected, err := ormer.Engine.ID(core.PK{settingOwner, settingName}).AllCols().Update(setting)
	if err != nil {
		return false, err
	}

	setting.apply()
	NotifyCluster("setting", "")
	return affected != 0, nil
}

func (setting *Setting) check() error {
	if setting.DbMaxOpenConns < 0 || setting.DbMaxIdleConns < 0 || setting.DbConnMaxLifetime < 0 || setting.DbConnMaxIdleTime < 0 {
		return fmt.Errorf("the connection pool settings cannot be negative")
	}
	if setting.DbMaxOpenConns > 0 && setting.DbMaxIdleConns > setting.DbMaxOpenConns {
		return fmt.Errorf("the max idle connections cannot be more than the max open connections")
	}
	if setting.RecordRetentionDays < 0 {
		return fmt.Errorf("the record retention days cannot be negative")
	}

	setting.DefaultEmailProvider = strings.TrimSpace(setting.DefaultEmailProvider)
	if setting.DefaultEmailProvider != "" {
		provider, err := getProvider("admin", setting.DefaultEmailProvider)
		if err != nil {
			return err
		}
		if provider == nil || provider.Category != "Email" {
			return fmt.Errorf("the default Email provider must be a global Email provider")
		}
	}

	setting.DefaultStorageProvider = strings.TrimSpace(setting.DefaultStorageProvider)
	if setting.DefaultStorageProvider != "" {
		provider, err := getProvider("admin", setting.DefaultStorageProvider)
		if err != nil {
			return err
		}
		if provider == nil || provider.Category != "Storage" {
			return fmt.Errorf("the default Storage provider must be a global Storage provider")
		}
	}

	setting.DcrDefaultOrganization = strings.TrimSpace(setting.DcrDefaultOrganization)
	if setting.DcrDefaultOrganization != "" {
		organization, err := getOrganization("admin", setting.DcrDefaultOrganization)
		if err != nil {
			return err
		}
		if organization == nil {
			return fmt.Errorf("the organization: %s does not exist", setting.DcrDefaultOrganization)
		}
	}

	tags := []string{}
	for _, tag := range setting.CustomHtmlAllowedTags {
		tag = strings.ToLower(strings.Trim(strings.TrimSpace(tag), "<>/ "))
		if tag == "" || util.InSlice(tags, tag) {
			continue
		}
		if tag == "script" {
			return fmt.Errorf("script cannot be allowed in custom HTML, a global admin can enable custom scripts of an application instead")
		}
		if !reHtmlTagName.MatchString(tag) {
			return fmt.Errorf("%s is not an HTML element name", tag)
		}
		tags = append(tags, tag)
	}
	setting.CustomHtmlAllowedTags = tags

	urls := []string{}
	for _, prefix := range setting.CustomHtmlAllowedUrls {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" || util.InSlice(urls, prefix) {
			continue
		}
		if prefix == "*" || strings.HasPrefix(prefix, "data:") || strings.HasPrefix(prefix, "javascript:") {
			return fmt.Errorf("%s is not a URL prefix", prefix)
		}
		urls = append(urls, prefix)
	}
	setting.CustomHtmlAllowedUrls = urls
	return nil
}

var reHtmlTagName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// apply only touches the main database's pool, the syncers' databases keep their own
func (setting *Setting) apply() {
	ormer.Engine.SetMaxOpenConns(setting.DbMaxOpenConns)

	maxIdleConns := setting.DbMaxIdleConns
	if maxIdleConns == 0 {
		// 0 would keep no idle connection at all, while database/sql keeps 2 by default
		maxIdleConns = 2
	}
	ormer.Engine.SetMaxIdleConns(maxIdleConns)

	ormer.Engine.SetConnMaxLifetime(time.Duration(setting.DbConnMaxLifetime) * time.Second)
	// at most half of the idle limit of a proxy in between (Pgpool client_idle_limit), so a request never picks a connection the proxy has closed
	ormer.Engine.DB().DB.SetConnMaxIdleTime(time.Duration(setting.DbConnMaxIdleTime) * time.Second)

	conf.SetShowCloudPromotion(setting.ShowCloudPromotion)
	conf.SetHasDefaultEmailProvider(setting.DefaultEmailProvider != "")
	conf.SetCustomHtmlAllowed(setting.CustomHtmlAllowedTags, setting.CustomHtmlAllowedUrls)
	dcrDefaultOrganization.Store(setting.DcrDefaultOrganization)

	updatedTime, _ := time.Parse(time.RFC3339, setting.UpdatedTime)
	currentHeadHtml.Store(&headHtmlState{html: setting.HeadHtml, updatedTime: updatedTime})

	edition.SetStoredLicense(setting.License)
}

func GetDefaultEmailProvider() (*Provider, error) {
	setting, err := GetSetting()
	if err != nil || setting == nil || setting.DefaultEmailProvider == "" {
		return nil, err
	}

	provider, err := getProvider("admin", setting.DefaultEmailProvider)
	if err != nil || provider == nil || provider.Category != "Email" {
		return nil, err
	}
	return provider, nil
}

func GetDefaultStorageProvider() (*Provider, error) {
	setting, err := GetSetting()
	if err != nil || setting == nil || setting.DefaultStorageProvider == "" {
		return nil, err
	}

	provider, err := getProvider("admin", setting.DefaultStorageProvider)
	if err != nil || provider == nil || provider.Category != "Storage" {
		return nil, err
	}
	return provider, nil
}

func initBuiltInSetting() *Setting {
	setting, err := GetSetting()
	if err != nil {
		panic(err)
	}
	if setting != nil {
		return setting
	}

	currentTime := util.GetCurrentTime()
	setting = &Setting{
		Owner:       settingOwner,
		Name:        settingName,
		CreatedTime: currentTime,
		UpdatedTime: currentTime,
	}
	_, err = ormer.Engine.Insert(setting)
	if err != nil {
		panic(err)
	}
	return setting
}

// InitSetting applies the setting at startup, then rereads it every minute so that a change saved on
// another Casdoor instance sharing the same database also takes effect here
func init() {
	RegisterClusterEvent("setting", func(string) {
		setting, err := GetSetting()
		if err == nil && setting != nil {
			setting.apply()
		}
	})
}

func InitSetting() {
	initBuiltInSetting().apply()
	initLicenseReporter()

	util.SafeGoroutine(func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			setting, err := GetSetting()
			if err != nil {
				fmt.Printf("InitSetting() error: %s\n", err.Error())
				continue
			}
			if setting != nil {
				setting.apply()
			}
		}
	})
}
