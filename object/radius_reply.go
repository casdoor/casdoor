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
	"strconv"

	"github.com/casdoor/casdoor/util"
)

// RadiusReplyAttribute is a RADIUS attribute the built-in RADIUS server puts into the Access-Accept
// sent to the members of a group, e.g. vendor 2636 type 1 (Juniper-Local-User-Name) to map a Junos
// administrator to a local user template. VendorId 0 means a standard attribute.
type RadiusReplyAttribute struct {
	VendorId uint32 `json:"vendorId"`
	Type     int    `json:"type"`
	Format   string `json:"format"`
	Value    string `json:"value"`
}

const (
	RadiusReplyFormatString  = "String"
	RadiusReplyFormatInteger = "Integer"
)

// standard attributes that only the server itself may set in a reply
var reservedRadiusReplyTypes = map[int]bool{
	2:  true, // User-Password
	3:  true, // CHAP-Password
	24: true, // State
	26: true, // Vendor-Specific, set a vendor ID instead
	79: true, // EAP-Message
	80: true, // Message-Authenticator
}

func checkRadiusReplyAttributes(attributes []*RadiusReplyAttribute) error {
	for i, attribute := range attributes {
		if attribute == nil {
			return fmt.Errorf("RADIUS reply attribute %d is empty", i+1)
		}
		if attribute.Type < 1 || attribute.Type > 255 {
			return fmt.Errorf("RADIUS reply attribute %d: type must be between 1 and 255", i+1)
		}
		if attribute.VendorId == 0 && reservedRadiusReplyTypes[attribute.Type] {
			return fmt.Errorf("RADIUS reply attribute %d: standard attribute %d can't be set", i+1, attribute.Type)
		}
		if _, err := attribute.Encode(); err != nil {
			return fmt.Errorf("RADIUS reply attribute %d: %s", i+1, err.Error())
		}
	}
	return nil
}

// Encode returns the attribute value, wrapped in a vendor sub-attribute (type, length, value) when VendorId is set.
func (attribute *RadiusReplyAttribute) Encode() ([]byte, error) {
	var value []byte
	switch attribute.Format {
	case "", RadiusReplyFormatString:
		value = []byte(attribute.Value)
	case RadiusReplyFormatInteger:
		i, err := strconv.ParseUint(attribute.Value, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("value %q is not an unsigned 32-bit integer", attribute.Value)
		}
		value = []byte{byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)}
	default:
		return nil, fmt.Errorf("unknown format %q", attribute.Format)
	}

	if len(value) == 0 {
		return nil, fmt.Errorf("value can't be empty")
	}

	if attribute.VendorId == 0 {
		if len(value) > 253 {
			return nil, fmt.Errorf("value is longer than 253 bytes")
		}
		return value, nil
	}

	if len(value) > 247 {
		return nil, fmt.Errorf("value is longer than 247 bytes")
	}
	sub := make([]byte, 2+len(value))
	sub[0] = byte(attribute.Type)
	sub[1] = byte(len(sub))
	copy(sub[2:], value)
	return sub, nil
}

// GetUserRadiusReplyAttributes collects the RADIUS reply attributes of the user's groups, in the order of user.Groups.
func GetUserRadiusReplyAttributes(user *User) ([]*RadiusReplyAttribute, error) {
	res := []*RadiusReplyAttribute{}
	seen := map[RadiusReplyAttribute]bool{}
	for _, groupId := range user.Groups {
		owner, name, err := util.GetOwnerAndNameFromIdWithError(groupId)
		if err != nil || owner != user.Owner {
			continue
		}
		group, err := getGroup(owner, name)
		if err != nil {
			return nil, err
		}
		if group == nil {
			continue
		}

		for _, attribute := range group.RadiusReplyAttributes {
			if attribute == nil || seen[*attribute] {
				continue
			}
			seen[*attribute] = true
			res = append(res, attribute)
		}
	}
	return res, nil
}
