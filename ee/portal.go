// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"fmt"
	"strings"

	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

const (
	PortalEntryApplication = "app"
	PortalEntryLink        = "link"

	maxPortalRecent    = 12
	maxPortalFavorites = 100
)

// PortalPreference is what a user pinned in the portal and opened from it lately
type PortalPreference struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`

	Favorites []string `xorm:"mediumtext" json:"favorites"`
	Recent    []string `xorm:"mediumtext" json:"recent"`
}

type PortalEntry struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Logo        string   `json:"logo"`
	Url         string   `json:"url"`
	Group       string   `json:"group"`
	Tags        []string `json:"tags"`
	Order       int      `json:"order"`
}

type Portal struct {
	Organization string         `json:"organization"`
	Title        string         `json:"title"`
	Logo         string         `json:"logo"`
	LogoDark     string         `json:"logoDark"`
	Notice       string         `json:"notice"`
	GroupOrder   []string       `json:"groupOrder"`
	Entries      []*PortalEntry `json:"entries"`
	Favorites    []string       `json:"favorites"`
	Recent       []string       `json:"recent"`
	Recommended  []string       `json:"recommended"`
}

func getPortalApplicationUrl(application *object.Application, user *object.User) string {
	if application.PortalUrl != "" {
		return application.PortalUrl
	}

	if application.HomepageUrl == "<custom-url>" {
		return user.Homepage
	}
	if application.HomepageUrl != "" {
		return application.HomepageUrl
	}

	// a SAML application without a homepage is signed in to by IdP-initiated SSO
	if application.SamlReplyUrl != "" {
		return fmt.Sprintf("/login/saml/authorize/%s/%s", application.Owner, application.Name)
	}
	return ""
}

func isPortalLinkVisible(link *object.PortalLink, user *object.User) bool {
	if len(link.Groups) == 0 || user.IsAdmin {
		return true
	}

	for _, group := range link.Groups {
		groupId := group
		if !strings.Contains(group, "/") {
			groupId = util.GetId(user.Owner, group)
		}
		if util.InSlice(user.Groups, groupId) {
			return true
		}
	}
	return false
}

func getPortalEntries(user *object.User, organization *object.Organization, lang string) ([]*PortalEntry, error) {
	applications, err := object.GetOrganizationApplications("admin", user.Owner)
	if err != nil {
		return nil, err
	}

	applications, err = object.GetAllowedApplications(applications, user.GetId(), lang)
	if err != nil {
		return nil, err
	}

	entries := []*PortalEntry{}
	for _, application := range applications {
		if application.HideInPortal {
			continue
		}

		url := getPortalApplicationUrl(application, user)
		if url == "" {
			continue
		}

		entries = append(entries, &PortalEntry{
			Key:         fmt.Sprintf("%s:%s", PortalEntryApplication, application.Name),
			Type:        PortalEntryApplication,
			Name:        application.Name,
			DisplayName: application.DisplayName,
			Description: application.Description,
			Logo:        application.Logo,
			Url:         url,
			Group:       application.Group,
			Tags:        application.Tags,
			Order:       application.Order,
		})
	}

	if organization.Portal != nil {
		for i, link := range organization.Portal.Links {
			if link == nil || link.Name == "" || link.Url == "" || !isPortalLinkVisible(link, user) {
				continue
			}

			entries = append(entries, &PortalEntry{
				Key:         fmt.Sprintf("%s:%s", PortalEntryLink, link.Name),
				Type:        PortalEntryLink,
				Name:        link.Name,
				DisplayName: link.DisplayName,
				Description: link.Description,
				Logo:        link.Logo,
				Url:         link.Url,
				Group:       link.Group,
				Order:       i,
			})
		}
	}

	return entries, nil
}

func getPortalPreference(user *object.User) (*PortalPreference, error) {
	preference := PortalPreference{Owner: user.Owner, Name: user.Name}
	existed, err := object.GetOrmer().Engine.Get(&preference)
	if err != nil {
		return nil, err
	}
	if !existed {
		return nil, nil
	}
	return &preference, nil
}

func savePortalPreference(user *object.User, update func(preference *PortalPreference)) error {
	preference, err := getPortalPreference(user)
	if err != nil {
		return err
	}

	if preference == nil {
		preference = &PortalPreference{Owner: user.Owner, Name: user.Name, CreatedTime: util.GetCurrentTime()}
		update(preference)
		preference.UpdatedTime = preference.CreatedTime
		_, err = object.GetOrmer().Engine.Insert(preference)
		return err
	}

	update(preference)
	preference.UpdatedTime = util.GetCurrentTime()
	_, err = object.GetOrmer().Engine.ID(core.PK{preference.Owner, preference.Name}).Cols("favorites", "recent", "updated_time").Update(preference)
	return err
}

// filterPortalKeys keeps the keys of the entries the user can still open, in their order
func filterPortalKeys(keys []string, entries []*PortalEntry) []string {
	res := []string{}
	for _, key := range keys {
		for _, entry := range entries {
			if entry.Key == key {
				res = append(res, key)
				break
			}
		}
	}
	return res
}

// translatePortal shows the texts of the portal in the user's language where the organization translated them
func translatePortal(portal *Portal, translations []*object.PortalTranslation, lang string) {
	texts := map[string]string{}
	for _, translation := range translations {
		if translation != nil && translation.Language == lang && translation.Text != "" && translation.Translation != "" {
			texts[translation.Text] = translation.Translation
		}
	}
	if len(texts) == 0 {
		return
	}

	translate := func(text string) string {
		if res, ok := texts[text]; ok {
			return res
		}
		return text
	}

	portal.Title = translate(portal.Title)
	portal.Notice = translate(portal.Notice)
	groupOrder := []string{}
	for _, group := range portal.GroupOrder {
		groupOrder = append(groupOrder, translate(group))
	}
	portal.GroupOrder = groupOrder
	for _, entry := range portal.Entries {
		entry.DisplayName = translate(entry.DisplayName)
		entry.Description = translate(entry.Description)
		entry.Group = translate(entry.Group)
	}
}

// GetPortal returns the applications and links the user can open from the portal of their organization
func GetPortal(user *object.User, lang string) (*Portal, error) {
	organization, err := object.GetOrganizationByUser(user)
	if err != nil {
		return nil, err
	}
	if organization == nil {
		return nil, fmt.Errorf("the organization: %s is not found", user.Owner)
	}

	entries, err := getPortalEntries(user, organization, lang)
	if err != nil {
		return nil, err
	}

	portal := &Portal{
		Organization: organization.Name,
		Title:        organization.DisplayName,
		Logo:         organization.Logo,
		LogoDark:     organization.LogoDark,
		Entries:      entries,
		GroupOrder:   []string{},
		Recommended:  []string{},
	}
	if organization.Portal != nil {
		if organization.Portal.Title != "" {
			portal.Title = organization.Portal.Title
		}
		portal.Notice = organization.Portal.Notice
		portal.GroupOrder = organization.Portal.GroupOrder
		portal.Recommended = filterPortalKeys(organization.Portal.Recommended, entries)
		translatePortal(portal, organization.Portal.Translations, lang)
	}

	preference, err := getPortalPreference(user)
	if err != nil {
		return nil, err
	}

	// until a user pins their own, the portal starts them with what the organization recommends
	if preference != nil && preference.Favorites != nil {
		portal.Favorites = filterPortalKeys(preference.Favorites, entries)
	} else {
		portal.Favorites = portal.Recommended
	}
	portal.Recent = []string{}
	if preference != nil {
		portal.Recent = filterPortalKeys(preference.Recent, entries)
	}

	return portal, nil
}

// OpenPortalEntry puts the entry first in the user's recently opened ones
func OpenPortalEntry(user *object.User, key string) error {
	if key == "" || len(key) > 200 {
		return fmt.Errorf("invalid portal entry: %s", key)
	}

	return savePortalPreference(user, func(preference *PortalPreference) {
		recent := []string{key}
		for _, item := range preference.Recent {
			if item != key && len(recent) < maxPortalRecent {
				recent = append(recent, item)
			}
		}
		preference.Recent = recent
	})
}

func SetPortalFavorites(user *object.User, favorites []string) error {
	res := []string{}
	for _, key := range favorites {
		if key == "" || len(key) > 200 || util.InSlice(res, key) {
			continue
		}
		res = append(res, key)
	}
	if len(res) > maxPortalFavorites {
		res = res[:maxPortalFavorites]
	}

	return savePortalPreference(user, func(preference *PortalPreference) {
		preference.Favorites = res
	})
}

func deletePortalPreference(owner string, name string) error {
	_, err := object.GetOrmer().Engine.ID(core.PK{owner, name}).Delete(&PortalPreference{})
	return err
}
