// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/beego/beego/v2/core/logs"
	"github.com/casdoor/casdoor/action"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/object"
)

// runPasswordChecks runs the organization's password check actions, returning the reason of the first that refuses
func runPasswordChecks(owner string, policy *object.SecurityPolicy, password string, username string, isSignin bool) string {
	for _, name := range policy.PasswordCheckPlugins {
		m, _, err := object.GetInstalledAction(owner, name, "password-check")
		if err != nil {
			logs.Warn("the password check: %s is skipped: %s", name, err.Error())
			continue
		}
		resp, err := action.CheckPassword(m, &action.Config{}, password, username, isSignin)
		if err != nil {
			logs.Warn("the password check: %s is skipped: %s", name, err.Error())
			continue
		}
		if !resp.Ok {
			return resp.Reason
		}
	}
	return ""
}

// checkPasswordSecurityPolicy refuses the passwords that a check action of the organization refuses
func checkPasswordSecurityPolicy(organization *object.Organization, password string, username string, lang string) string {
	policy := GetSecurityPolicy(organization)
	if policy == nil || password == "" || len(policy.PasswordCheckPlugins) == 0 {
		return ""
	}

	reason := runPasswordChecks(organization.Name, policy, password, username, false)
	if reason != "" {
		return fmt.Sprintf(i18n.Translate(lang, "check:The password is not allowed: %s"), reason)
	}
	return ""
}

// MarkWeakPasswordOnSignin asks the user to change the password at this sign-in when a check action of the
// organization refuses it, e.g. because it has appeared in data breaches since it was set
func MarkWeakPasswordOnSignin(user *object.User, password string) {
	if user == nil || user.NeedUpdatePassword || password == "" {
		return
	}
	policy := GetCachedSecurityPolicy(user.Owner)
	if policy == nil || len(policy.PasswordCheckPlugins) == 0 {
		return
	}

	if runPasswordChecks(user.Owner, policy, password, user.Name, true) == "" {
		return
	}

	user.NeedUpdatePassword = true
	_, err := object.GetOrmer().Engine.Where("owner = ? and name = ?", user.Owner, user.Name).Cols("need_update_password").Update(user)
	if err != nil {
		logs.Warn("the user: %s is not asked to change the password: %s", user.GetId(), err.Error())
	}
}

const stuffingWindow = 10 * time.Minute

// minStuffingFailureThreshold keeps a few people who mistype their passwords behind the NAT of one office or school
// from blocking everyone else there, a lower threshold set by an organization is raised to it
const minStuffingFailureThreshold = 5

// GetStuffingFailureThreshold is how many accounts may fail to sign in from one IP within 10 minutes before it is
// blocked, 0 is never
func GetStuffingFailureThreshold(policy *object.SecurityPolicy) int {
	if policy == nil || policy.StuffingFailureThreshold <= 0 {
		return 0
	}
	if policy.StuffingFailureThreshold < minStuffingFailureThreshold {
		return minStuffingFailureThreshold
	}
	return policy.StuffingFailureThreshold
}

// getStuffingAccount names the account a failed sign-in was for, so that a user who tries the username, the email and
// the phone of the same account counts once
func getStuffingAccount(organization string, username string) string {
	username = strings.TrimSpace(username)
	user, err := object.GetUserByFields(organization, username)
	if err == nil && user != nil {
		return strings.ToLower(user.Name)
	}
	return strings.ToLower(username)
}

type stuffingRecord struct {
	failures     map[string]time.Time
	blockedUntil time.Time
}

var (
	stuffingRecords = map[string]*stuffingRecord{}
	stuffingLock    sync.Mutex
)

// CheckCredentialStuffing refuses the sign-ins from an IP that has been blocked for trying many accounts
func CheckCredentialStuffing(organization string, clientIp string, lang string) error {
	policy := GetCachedSecurityPolicy(organization)
	if GetStuffingFailureThreshold(policy) == 0 || clientIp == "" {
		return nil
	}

	stuffingLock.Lock()
	defer stuffingLock.Unlock()
	record := stuffingRecords[organization+"/"+clientIp]
	if record != nil && time.Now().Before(record.blockedUntil) {
		minutes := int(time.Until(record.blockedUntil).Minutes()) + 1
		return object.NewSigninError(object.SigninReasonAccountFrozen, fmt.Sprintf(i18n.Translate(lang, "check:Too many accounts failed to sign in from your IP address, please wait for %d minutes and try again"), minutes))
	}
	return nil
}

// GetCredentialStuffingBlockedIps lists the IPs that are blocked from signing in to the organization right now
func GetCredentialStuffingBlockedIps(organization string) []string {
	stuffingLock.Lock()
	defer stuffingLock.Unlock()

	res := []string{}
	now := time.Now()
	prefix := organization + "/"
	for key, record := range stuffingRecords {
		if strings.HasPrefix(key, prefix) && now.Before(record.blockedUntil) {
			res = append(res, strings.TrimPrefix(key, prefix))
		}
	}
	sort.Strings(res)
	return res
}

// RecordCredentialStuffingFailure counts the distinct accounts that fail to sign in from an IP, and blocks the IP
// when they reach the organization's StuffingFailureThreshold within 10 minutes
func RecordCredentialStuffingFailure(organization string, clientIp string, username string) {
	policy := GetCachedSecurityPolicy(organization)
	threshold := GetStuffingFailureThreshold(policy)
	if threshold == 0 || clientIp == "" || strings.TrimSpace(username) == "" {
		return
	}
	account := getStuffingAccount(organization, username)

	stuffingLock.Lock()
	defer stuffingLock.Unlock()

	now := time.Now()
	for key, record := range stuffingRecords {
		for name, t := range record.failures {
			if now.Sub(t) > stuffingWindow {
				delete(record.failures, name)
			}
		}
		if len(record.failures) == 0 && now.After(record.blockedUntil) {
			delete(stuffingRecords, key)
		}
	}

	key := organization + "/" + clientIp
	record := stuffingRecords[key]
	if record == nil {
		record = &stuffingRecord{failures: map[string]time.Time{}}
		stuffingRecords[key] = record
	}
	record.failures[account] = now
	if len(record.failures) < threshold || now.Before(record.blockedUntil) {
		return
	}

	blockMinutes := policy.StuffingBlockMinutes
	if blockMinutes <= 0 {
		blockMinutes = 60
	}
	record.blockedUntil = now.Add(time.Duration(blockMinutes) * time.Minute)
	count := len(record.failures)
	record.failures = map[string]time.Time{}

	go func() {
		org, err := object.LookupOrganization("admin", organization)
		if err != nil || org == nil {
			return
		}
		logs.Warn("blocked %s for %d minutes: %d accounts of the organization: %s failed to sign in from it within 10 minutes", clientIp, blockMinutes, count, organization)
		SendSecurityAlert(org, fmt.Sprintf("[%s] Credential stuffing blocked from %s", organization, clientIp),
			fmt.Sprintf("%d different accounts failed to sign in from %s within 10 minutes. The IP address is blocked from signing in for %d minutes.", count, clientIp, blockMinutes))
	}()
}

// ClearCredentialStuffingFailure forgets the failures of an account that then signs in from the IP: its user only
// mistyped the password, an attacker who tries leaked passwords rarely gets in
func ClearCredentialStuffingFailure(organization string, clientIp string, username string) {
	if clientIp == "" || username == "" {
		return
	}

	stuffingLock.Lock()
	defer stuffingLock.Unlock()
	record := stuffingRecords[organization+"/"+clientIp]
	if record != nil {
		delete(record.failures, strings.ToLower(username))
	}
}
