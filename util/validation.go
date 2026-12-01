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

package util

import (
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"

	"github.com/nyaruka/phonenumbers"
)

var (
	rePhone                    *regexp.Regexp
	ReWhiteSpace               *regexp.Regexp
	ReFieldWhiteList           *regexp.Regexp
	ReFieldWhiteListIdentifier *regexp.Regexp
	ReUserName                 *regexp.Regexp
	ReUserNameWithEmail        *regexp.Regexp
)

func init() {
	rePhone, _ = regexp.Compile(`(\d{3})\d*(\d{4})`)
	ReWhiteSpace, _ = regexp.Compile(`\s`)
	ReFieldWhiteList, _ = regexp.Compile(`^[A-Za-z0-9]+$`)
	ReFieldWhiteListIdentifier, _ = regexp.Compile(`^[A-Za-z][A-Za-z0-9_]*$`)
	ReUserName, _ = regexp.Compile("^[a-zA-Z0-9]+([-._][a-zA-Z0-9]+)*$")
	ReUserNameWithEmail, _ = regexp.Compile(`^(([a-zA-Z0-9]+([-._][a-zA-Z0-9]+)*)|([a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}))$`) // Add support for email formats
}

func IsEmailValid(email string) bool {
	_, err := mail.ParseAddress(email)
	return err == nil
}

func IsPhoneValid(phone string, countryCode string) bool {
	phoneNumber, err := phonenumbers.Parse(phone, countryCode)
	if err != nil {
		return false
	}
	return phonenumbers.IsValidNumber(phoneNumber)
}

func IsPhoneAllowInRegin(countryCode string, allowRegions []string) bool {
	if InSlice(allowRegions, "All") {
		return true
	}
	return InSlice(allowRegions, countryCode)
}

func IsRegexp(s string) (bool, error) {
	if _, err := regexp.Compile(s); err != nil {
		return false, err
	}
	return regexp.QuoteMeta(s) != s, nil
}

func IsInvitationCodeMatch(pattern string, invitationCode string) (bool, error) {
	if !strings.HasPrefix(pattern, "^") {
		pattern = "^" + pattern
	}
	if !strings.HasSuffix(pattern, "$") {
		pattern = pattern + "$"
	}
	return regexp.MatchString(pattern, invitationCode)
}

func GetE164Number(phone string, countryCode string) (string, bool) {
	phoneNumber, _ := phonenumbers.Parse(phone, countryCode)
	return phonenumbers.Format(phoneNumber, phonenumbers.E164), phonenumbers.IsValidNumber(phoneNumber)
}

// GetNormalizedPhone converts a phone number like "+48 666 666 666" into the national number
// in digits only (e.g. "666666666") and the region code (e.g. "PL"), it returns the input
// unchanged when the phone number is invalid.
func GetNormalizedPhone(phone string, countryCode string) (string, string, bool) {
	phoneNumber, err := phonenumbers.Parse(phone, countryCode)
	if err != nil || !phonenumbers.IsValidNumber(phoneNumber) {
		return phone, countryCode, false
	}

	// Only take the region from the number itself when it is in the international format,
	// so that a shared calling code like "+1" doesn't overwrite the chosen country code
	normalizedCountryCode := countryCode
	if normalizedCountryCode == "" || strings.HasPrefix(strings.TrimSpace(phone), "+") {
		if regionCode := phonenumbers.GetRegionCodeForNumber(phoneNumber); regionCode != "" {
			normalizedCountryCode = regionCode
		}
	}

	return fmt.Sprintf("%d", phoneNumber.GetNationalNumber()), normalizedCountryCode, true
}

func GetCountryCode(prefix string, phone string) (string, error) {
	if prefix == "" || phone == "" {
		return "", nil
	}

	phoneNumber, err := phonenumbers.Parse(fmt.Sprintf("+%s%s", prefix, phone), "")
	if err != nil {
		return "", err
	}

	countryCode := phonenumbers.GetRegionCodeForNumber(phoneNumber)
	if countryCode == "" {
		return "", fmt.Errorf("country code not found for phone prefix: %s", prefix)
	}

	return countryCode, nil
}

var secretFields = []string{
	"password", "passwordsalt", "clientsecret", "clientsecret2", "accesssecret", "secretkey",
	"privatekey", "totpsecret", "recoverycodes", "masterpassword", "masterverificationcode",
	"defaultpassword", "passwordobfuscatorkey", "sshpassword", "webauthncredentials", "faceids",
	"refreshtoken", "refreshtokenhash", "idtoken", "idtokenhash", "originaltoken",
	"originalrefreshtoken", "registrationaccesstoken", "codechallenge", "accesstokenhash",
	"managedaccounts", "mfaaccounts", "httpheaders", "kerberoskeytab",
}

func FilterField(field string) bool {
	if !ReFieldWhiteList.MatchString(field) {
		return false
	}
	return !InSlice(secretFields, strings.ToLower(field))
}

// FilterSQLIdentifier validates that field is a safe SQL column identifier.
// It allows letters, digits, and underscores (e.g. "id_card", "created_time"),
// and requires the name to start with a letter to block numeric/special-char attacks.
func FilterSQLIdentifier(field string) bool {
	return ReFieldWhiteListIdentifier.MatchString(field)
}

func IsValidOrigin(origin string) (bool, error) {
	urlObj, err := url.Parse(origin)
	if err != nil {
		return false, err
	}
	if urlObj == nil {
		return false, nil
	}

	originHostOnly := ""
	if urlObj.Host != "" {
		originHostOnly = fmt.Sprintf("%s://%s", urlObj.Scheme, urlObj.Hostname())
	}

	res := originHostOnly == "http://localhost" || originHostOnly == "https://localhost" || originHostOnly == "http://127.0.0.1" || originHostOnly == "http://casdoor-authenticator" || strings.HasSuffix(originHostOnly, ".chromiumapp.org")
	// the browser extension that fills sign-in forms calls the API with a bearer token from its service worker, a
	// cross-origin request with cookies is still treated as anonymous
	res = res || urlObj.Scheme == "chrome-extension" || urlObj.Scheme == "moz-extension"
	return res, nil
}
