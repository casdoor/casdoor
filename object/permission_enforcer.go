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
	"strings"

	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/config"
	"github.com/casbin/casbin/v2/log"
	"github.com/casbin/casbin/v2/model"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/util"
	xormadapter "github.com/casdoor/xorm-adapter/v3"
)

func getPermissionEnforcer(p *Permission, permissionIDs ...string) (*casbin.Enforcer, error) {
	return newPermissionEnforcer(p, false, permissionIDs...)
}

// getEnforcingPermissionEnforcer drops the policies of disabled roles in memory, so it is only for checks, never for writing policies
func getEnforcingPermissionEnforcer(p *Permission, permissionIDs ...string) (*casbin.Enforcer, error) {
	return newPermissionEnforcer(p, true, permissionIDs...)
}

func newPermissionEnforcer(p *Permission, isEnforcing bool, permissionIDs ...string) (*casbin.Enforcer, error) {
	// Init an enforcer instance without specifying a model or adapter.
	// If you specify an adapter, it will load all policies, which is a
	// heavy process that can slow down the application.
	enforcer, err := casbin.NewEnforcer(&log.DefaultLogger{}, false)
	if err != nil {
		return nil, err
	}

	err = p.setEnforcerModel(enforcer)
	if err != nil {
		return nil, err
	}

	err = p.setEnforcerAdapter(enforcer)
	if err != nil {
		return nil, err
	}

	targetPermissions, err := getPermissionEnforcerTargets(p, permissionIDs...)
	if err != nil {
		return nil, err
	}

	policyFilterV5 := []string{p.GetId()}
	if len(permissionIDs) != 0 {
		policyFilterV5 = permissionIDs
	}

	if isEnforcing {
		targetPermissions = getEnabledPermissions(targetPermissions)
		policyFilterV5 = []string{}
		for _, permission := range targetPermissions {
			policyFilterV5 = append(policyFilterV5, permission.GetId())
		}
	}

	if len(policyFilterV5) != 0 {
		policyFilter := xormadapter.Filter{
			// Permission enforcers only persist p rules. Legacy g rows are rebuilt from roles at runtime.
			Ptype: []string{"p"},
			V5:    policyFilterV5,
		}

		err = enforcer.LoadFilteredPolicy(policyFilter)
		if err != nil {
			return nil, err
		}
	}

	roleResolver := newPermissionRoleResolver()

	// we can rebuild group policies in memory
	err = loadRuntimeGroupingPolicies(enforcer, targetPermissions, roleResolver)
	if err != nil {
		return nil, err
	}

	if isEnforcing {
		err = removeDisabledRolePolicies(enforcer, targetPermissions, roleResolver)
		if err != nil {
			return nil, err
		}
	}

	return enforcer, nil
}

func getEnabledPermissions(permissions []*Permission) []*Permission {
	res := []*Permission{}
	for _, permission := range permissions {
		if permission.IsEnabled {
			res = append(res, permission)
		}
	}
	return res
}

func removeDisabledRolePolicies(enforcer *casbin.Enforcer, permissions []*Permission, roleResolver *permissionRoleResolver) error {
	disabledSubjects := map[string]bool{}
	for _, permission := range permissions {
		for _, roleId := range permission.Roles {
			if roleId == "*" || strings.HasSuffix(roleId, "/*") || util.InSlice(permission.Users, roleId) {
				continue
			}

			isDisabled, err := roleResolver.isRoleDisabled(roleId)
			if err != nil {
				return err
			}
			if isDisabled {
				disabledSubjects[permission.GetId()+"\x00"+roleId] = true
			}
		}
	}
	if len(disabledSubjects) == 0 {
		return nil
	}

	policies := [][]string{}
	for _, policy := range enforcer.GetPolicy() {
		if len(policy) >= 6 && disabledSubjects[policy[5]+"\x00"+policy[0]] {
			policies = append(policies, policy)
		}
	}
	if len(policies) == 0 {
		return nil
	}

	enforcer.EnableAutoSave(false)
	_, err := enforcer.RemovePolicies(policies)
	return err
}

func (p *Permission) setEnforcerAdapter(enforcer *casbin.Enforcer) error {
	tableName := "permission_rule"
	if len(p.Adapter) != 0 {
		adapterObj, err := getAdapter(p.Owner, p.Adapter)
		if err != nil {
			return err
		}

		if adapterObj != nil && adapterObj.Table != "" {
			if !adapterObj.UseSameDb && adapterObj.Owner != "built-in" {
				return fmt.Errorf("the adapter: %s of permission: %s must use the same DB as Casdoor", adapterObj.GetId(), p.GetId())
			}
			tableName = adapterObj.Table
		}
	}
	tableNamePrefix := conf.GetConfigString("tableNamePrefix")
	adapter, err := xormadapter.NewAdapterByEngineWithTableName(ormer.Engine, tableName, tableNamePrefix)
	if err != nil {
		return err
	}

	enforcer.SetAdapter(adapter)
	return nil
}

func (p *Permission) setEnforcerModel(enforcer *casbin.Enforcer) error {
	var permissionModel *Model
	var err error
	if p.Model != "" {
		permissionModel, err = GetModel(p.Model)
		if err != nil {
			return err
		}
	}

	// TODO: return error if permissionModel is nil.
	m := model.Model{}
	if permissionModel != nil {
		m, err = GetBuiltInModel(permissionModel.ModelText)
	} else {
		m, err = GetBuiltInModel("")
	}
	if err != nil {
		return err
	}

	err = enforcer.InitWithModelAndAdapter(m, nil)
	if err != nil {
		return err
	}
	return nil
}

func getPolicies(permission *Permission) [][]string {
	var policies [][]string

	permissionId := permission.GetId()
	domainExist := len(permission.Domains) > 0

	subjects := make([]string, 0, len(permission.Users)+len(permission.Groups)+len(permission.Roles))
	subjects = append(subjects, permission.Users...)
	for _, group := range permission.Groups {
		subjects = append(subjects, getPermissionGroupSubject(permission.Owner, group))
	}
	subjects = append(subjects, permission.Roles...)

	for _, subject := range subjects {
		for _, resource := range permission.Resources {
			for _, action := range permission.Actions {
				if domainExist {
					for _, domain := range permission.Domains {
						policies = append(policies, []string{subject, domain, resource, action, strings.ToLower(permission.Effect), permissionId})
					}
				} else {
					policies = append(policies, []string{subject, resource, action, strings.ToLower(permission.Effect), "", permissionId})
				}
			}
		}
	}

	return policies
}

func getPermissionGroupId(permissionOwner string, groupId string) string {
	if groupId == "*" {
		return util.GetId(permissionOwner, "*")
	}
	return groupId
}

func getPermissionGroupSubject(permissionOwner string, groupId string) string {
	return GetGroupWithPrefix(getPermissionGroupId(permissionOwner, groupId))
}

type permissionRoleResolver struct {
	rolesByOwner    map[string][]*Role
	roleByID        map[string]*Role
	disabledRoleIDs map[string]bool
}

func newPermissionRoleResolver() *permissionRoleResolver {
	return &permissionRoleResolver{
		rolesByOwner:    map[string][]*Role{},
		roleByID:        map[string]*Role{},
		disabledRoleIDs: map[string]bool{},
	}
}

func (r *permissionRoleResolver) getRoles(owner string) ([]*Role, error) {
	if roles, ok := r.rolesByOwner[owner]; ok {
		return roles, nil
	}

	roles, err := GetRoles(owner)
	if err != nil {
		return nil, err
	}

	enabledRoles := []*Role{}
	for _, role := range roles {
		if !role.IsEnabled {
			r.disabledRoleIDs[role.GetId()] = true
			continue
		}

		enabledRoles = append(enabledRoles, role)
		r.roleByID[role.GetId()] = role
	}
	r.rolesByOwner[owner] = enabledRoles

	return enabledRoles, nil
}

func (r *permissionRoleResolver) isRoleDisabled(roleId string) (bool, error) {
	owner, _ := util.GetOwnerAndNameFromIdNoCheck(roleId)
	_, err := r.getRoles(owner)
	if err != nil {
		return false, err
	}

	return r.disabledRoleIDs[roleId], nil
}

func (r *permissionRoleResolver) getRolesInRole(permissionOwner string, roleId string, visited map[string]struct{}) ([]*Role, error) {
	if roleId == "*" {
		roleId = util.GetId(permissionOwner, "*")
	}

	roleOwner, roleName, err := util.GetOwnerAndNameFromIdWithError(roleId)
	if err != nil {
		return []*Role{}, err
	}
	if roleName == "*" {
		roles, err := r.getRoles(roleOwner)
		if err != nil {
			return []*Role{}, err
		}

		return roles, nil
	}

	_, err = r.getRoles(roleOwner)
	if err != nil {
		return []*Role{}, err
	}

	role := r.roleByID[roleId]

	if role == nil {
		return []*Role{}, nil
	}
	visited[roleId] = struct{}{}

	roles := []*Role{role}
	for _, subRole := range role.Roles {
		if _, ok := visited[subRole]; !ok {
			subRoles, err := r.getRolesInRole(roleOwner, subRole, visited)
			if err != nil {
				return []*Role{}, err
			}

			roles = append(roles, subRoles...)
		}
	}

	return roles, nil
}

type permissionGroupResolver struct {
	groupsByOwner map[string][]*Group
	usersByGroup  map[string][]string
	policyLoaded  bool
}

func newPermissionGroupResolver() *permissionGroupResolver {
	return &permissionGroupResolver{
		groupsByOwner: map[string][]*Group{},
		usersByGroup:  map[string][]string{},
	}
}

func (r *permissionGroupResolver) getGroups(owner string) ([]*Group, error) {
	if groups, ok := r.groupsByOwner[owner]; ok {
		return groups, nil
	}

	groups, err := GetGroups(owner)
	if err != nil {
		return nil, err
	}

	r.groupsByOwner[owner] = groups
	return groups, nil
}

func (r *permissionGroupResolver) getUsersInGroup(permissionOwner string, groupId string) ([]string, error) {
	groupId = getPermissionGroupId(permissionOwner, groupId)
	if users, ok := r.usersByGroup[groupId]; ok {
		return users, nil
	}

	groupOwner, groupName, err := util.GetOwnerAndNameFromIdWithError(groupId)
	if err != nil {
		return nil, err
	}

	if groupName == "*" {
		groups, err := r.getGroups(groupOwner)
		if err != nil {
			return nil, err
		}

		usersByID := map[string]struct{}{}
		for _, group := range groups {
			groupUsers, err := r.getUsersInGroup(groupOwner, group.GetId())
			if err != nil {
				return nil, err
			}
			for _, user := range groupUsers {
				usersByID[user] = struct{}{}
			}
		}

		users := make([]string, 0, len(usersByID))
		for user := range usersByID {
			users = append(users, user)
		}
		r.usersByGroup[groupId] = users
		return users, nil
	}

	if userEnforcer == nil {
		return []string{}, nil
	}

	// Load the policy once per resolver, GetAllUsersByGroup() would otherwise
	// read the entire policy table again for every group of a "*" permission.
	if !r.policyLoaded {
		err = userEnforcer.LoadPolicy()
		if err != nil {
			return nil, err
		}
		r.policyLoaded = true
	}

	users, err := userEnforcer.getAllUsersByGroup(groupId)
	if err != nil {
		return nil, err
	}

	r.usersByGroup[groupId] = users
	return users, nil
}

func getPermissionEnforcerTargets(permission *Permission, permissionIDs ...string) ([]*Permission, error) {
	if len(permissionIDs) == 0 {
		return []*Permission{permission}, nil
	}

	permissions := make([]*Permission, 0, len(permissionIDs))
	visited := map[string]struct{}{}
	for _, permissionID := range permissionIDs {
		if _, ok := visited[permissionID]; ok {
			continue
		}

		targetPermission, err := GetPermission(permissionID)
		if err != nil {
			return nil, err
		}
		// The old ID of a renamed permission is no longer in the DB, but its old policies still need to be removed.
		if targetPermission == nil {
			visited[permissionID] = struct{}{}
			continue
		}

		permissions = append(permissions, targetPermission)
		visited[permissionID] = struct{}{}
	}

	return permissions, nil
}

func newRuntimeGroupingPolicy(sub string, roleId string, domain string) []string {
	return []string{sub, roleId, domain, "", "", ""}
}

func appendRuntimeGroupingPolicy(groupingPolicies *[][]string, visited map[string]struct{}, rule []string) {
	// we can't use []string as key, so use null character
	key := strings.Join(rule, "\x00")
	if _, ok := visited[key]; ok {
		return
	}

	*groupingPolicies = append(*groupingPolicies, rule)
	visited[key] = struct{}{}
}

func getRuntimeGroupingPolicies(permissions []*Permission, roleResolver *permissionRoleResolver) ([][]string, error) {
	var groupingPolicies [][]string
	visitedPolicies := map[string]struct{}{}
	groupResolver := newPermissionGroupResolver()

	for _, permission := range permissions {
		domainExist := len(permission.Domains) > 0
		for _, groupId := range permission.Groups {
			groupSubject := getPermissionGroupSubject(permission.Owner, groupId)
			users, err := groupResolver.getUsersInGroup(permission.Owner, groupId)
			if err != nil {
				return nil, err
			}

			for _, user := range users {
				if domainExist {
					for _, domain := range permission.Domains {
						appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(user, groupSubject, domain))
					}
				} else {
					appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(user, groupSubject, ""))
				}
			}
		}

		for _, roleId := range permission.Roles {
			visited := map[string]struct{}{}
			rolesInRole, err := roleResolver.getRolesInRole(permission.Owner, roleId, visited)
			if err != nil {
				return nil, err
			}

			for _, role := range rolesInRole {
				currentRoleID := role.GetId()
				for _, subUser := range role.Users {
					if domainExist {
						for _, domain := range permission.Domains {
							appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(subUser, currentRoleID, domain))
						}
					} else {
						appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(subUser, currentRoleID, ""))
					}
				}

				for _, subGroup := range role.Groups {
					groupSubject := getPermissionGroupSubject(role.Owner, subGroup)
					if domainExist {
						for _, domain := range permission.Domains {
							appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(groupSubject, currentRoleID, domain))
						}
					} else {
						appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(groupSubject, currentRoleID, ""))
					}

					users, err := groupResolver.getUsersInGroup(role.Owner, subGroup)
					if err != nil {
						return nil, err
					}
					for _, user := range users {
						if domainExist {
							for _, domain := range permission.Domains {
								appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(user, groupSubject, domain))
							}
						} else {
							appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(user, groupSubject, ""))
						}
					}
				}

				for _, subRole := range role.Roles {
					if roleResolver.disabledRoleIDs[subRole] {
						continue
					}

					if domainExist {
						for _, domain := range permission.Domains {
							appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(subRole, currentRoleID, domain))
						}
					} else {
						appendRuntimeGroupingPolicy(&groupingPolicies, visitedPolicies, newRuntimeGroupingPolicy(subRole, currentRoleID, ""))
					}
				}
			}
		}
	}

	return groupingPolicies, nil
}

func loadRuntimeGroupingPolicies(enforcer *casbin.Enforcer, targetPermissions []*Permission, roleResolver *permissionRoleResolver) error {
	if !HasRoleDefinition(enforcer.GetModel()) {
		return nil
	}

	groupingPolicies, err := getRuntimeGroupingPolicies(targetPermissions, roleResolver)
	if err != nil {
		return err
	}

	if len(groupingPolicies) == 0 {
		return nil
	}

	enforcer.EnableAutoSave(false)
	defer enforcer.EnableAutoSave(true)
	_, err = enforcer.AddGroupingPolicies(groupingPolicies)
	if err != nil {
		return err
	}

	return nil
}

func getPolicyKey(policy []string) string {
	return fmt.Sprintf("%q", policy)
}

// getPoliciesDiff returns the policies that only exist in oldPolicies and the ones that only exist
// in newPolicies.
func getPoliciesDiff(oldPolicies [][]string, newPolicies [][]string) ([][]string, [][]string) {
	oldPolicySet := make(map[string]struct{}, len(oldPolicies))
	for _, policy := range oldPolicies {
		oldPolicySet[getPolicyKey(policy)] = struct{}{}
	}

	newPolicySet := make(map[string]struct{}, len(newPolicies))
	for _, policy := range newPolicies {
		newPolicySet[getPolicyKey(policy)] = struct{}{}
	}

	removedPolicies := [][]string{}
	visitedPolicies := map[string]struct{}{}
	for _, policy := range oldPolicies {
		key := getPolicyKey(policy)
		if _, ok := newPolicySet[key]; ok {
			continue
		}
		if _, ok := visitedPolicies[key]; ok {
			continue
		}
		visitedPolicies[key] = struct{}{}
		removedPolicies = append(removedPolicies, policy)
	}

	addedPolicies := [][]string{}
	visitedPolicies = map[string]struct{}{}
	for _, policy := range newPolicies {
		key := getPolicyKey(policy)
		if _, ok := oldPolicySet[key]; ok {
			continue
		}
		if _, ok := visitedPolicies[key]; ok {
			continue
		}
		visitedPolicies[key] = struct{}{}
		addedPolicies = append(addedPolicies, policy)
	}

	return removedPolicies, addedPolicies
}

type permissionPolicyDiff struct {
	permission      *Permission
	permissionIds   []string
	removedPolicies [][]string
	addedPolicies   [][]string
}

// updatePermissionsPolicies replaces the Casbin policies of the old permissions by the ones of the
// new permissions. Only the difference between the old and the new policies is written, so adding a
// single role to a permission that already holds thousands of them no longer deletes and re-inserts
// every policy row of that permission.
func updatePermissionsPolicies(oldPermissions []*Permission, newPermissions []*Permission) error {
	if len(oldPermissions) != len(newPermissions) {
		return fmt.Errorf("updatePermissionsPolicies: the old permission count: %d doesn't match the new permission count: %d", len(oldPermissions), len(newPermissions))
	}

	movedOldPermissions := []*Permission{}
	movedNewPermissions := []*Permission{}

	diffs := map[string]*permissionPolicyDiff{}
	order := []string{}

	for i, newPermission := range newPermissions {
		oldPermission := oldPermissions[i]

		// The policies of the old and the new permission are stored in different enforcers.
		if oldPermission.GetModelAndAdapter() != newPermission.GetModelAndAdapter() {
			movedOldPermissions = append(movedOldPermissions, oldPermission)
			movedNewPermissions = append(movedNewPermissions, newPermission)
			continue
		}

		removedPolicies, addedPolicies := getPoliciesDiff(getPolicies(oldPermission), getPolicies(newPermission))
		if len(removedPolicies) == 0 && len(addedPolicies) == 0 {
			continue
		}

		key := newPermission.GetModelAndAdapter()
		diff, ok := diffs[key]
		if !ok {
			diff = &permissionPolicyDiff{permission: newPermission}
			diffs[key] = diff
			order = append(order, key)
		}

		diff.permissionIds = append(diff.permissionIds, newPermission.GetId())
		if oldPermission.GetId() != newPermission.GetId() {
			diff.permissionIds = append(diff.permissionIds, oldPermission.GetId())
		}
		diff.removedPolicies = append(diff.removedPolicies, removedPolicies...)
		diff.addedPolicies = append(diff.addedPolicies, addedPolicies...)
	}

	for _, key := range order {
		diff := diffs[key]

		enforcer, err := getPermissionEnforcer(diff.permission, diff.permissionIds...)
		if err != nil {
			return err
		}

		if len(diff.removedPolicies) != 0 {
			_, err = enforcer.RemovePolicies(diff.removedPolicies)
			if err != nil {
				return err
			}
		}

		if len(diff.addedPolicies) != 0 {
			_, err = enforcer.AddPolicies(diff.addedPolicies)
			if err != nil {
				return err
			}
		}
	}

	err := removePermissionsPolicies(movedOldPermissions)
	if err != nil {
		return err
	}

	return addPermissionsPolicies(movedNewPermissions)
}

func addPolicies(permission *Permission) error {
	enforcer, err := getPermissionEnforcer(permission)
	if err != nil {
		return err
	}

	policies := getPolicies(permission)

	_, err = enforcer.AddPolicies(policies)
	return err
}

func removePolicies(permission *Permission) error {
	enforcer, err := getPermissionEnforcer(permission)
	if err != nil {
		return err
	}

	policies := getPolicies(permission)

	_, err = enforcer.RemovePolicies(policies)
	return err
}

// applyPermissionsPolicies adds or removes the Casbin policies of the given permissions.
// Permissions that share the same model and adapter reuse a single enforcer, so the expensive
// enforcer construction (adapter setup, filtered policy load and runtime grouping policy rebuild)
// happens once per model/adapter group instead of once per permission.
func applyPermissionsPolicies(permissions []*Permission, add bool) error {
	if len(permissions) == 0 {
		return nil
	}

	groups := map[string][]*Permission{}
	order := []string{}
	for _, permission := range permissions {
		key := permission.GetModelAndAdapter()
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], permission)
	}

	for _, key := range order {
		group := groups[key]

		permissionIds := make([]string, 0, len(group))
		for _, permission := range group {
			permissionIds = append(permissionIds, permission.GetId())
		}

		enforcer, err := getPermissionEnforcer(group[0], permissionIds...)
		if err != nil {
			return err
		}

		policies := [][]string{}
		for _, permission := range group {
			policies = append(policies, getPolicies(permission)...)
		}

		if add {
			_, err = enforcer.AddPolicies(policies)
		} else {
			_, err = enforcer.RemovePolicies(policies)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

func addPermissionsPolicies(permissions []*Permission) error {
	return applyPermissionsPolicies(permissions, true)
}

func removePermissionsPolicies(permissions []*Permission) error {
	return applyPermissionsPolicies(permissions, false)
}

func Enforce(permission *Permission, request []interface{}, permissionIds ...string) (bool, error) {
	enforcer, err := getEnforcingPermissionEnforcer(permission, permissionIds...)
	if err != nil {
		return false, err
	}

	// Convert each element: JSON-object strings and maps become anonymous structs
	// so Casbin can evaluate ABAC rules with dot-notation (e.g. r.sub.DivisionGuid).
	interfaceRequest := util.InterfaceToEnforceArray(request)

	return enforcer.Enforce(interfaceRequest...)
}

func BatchEnforce(permission *Permission, requests [][]interface{}, permissionIds ...string) ([]bool, error) {
	enforcer, err := getEnforcingPermissionEnforcer(permission, permissionIds...)
	if err != nil {
		return nil, err
	}

	// Convert each element in every row for ABAC support.
	interfaceRequests := util.InterfaceToEnforceArray2d(requests)

	return enforcer.BatchEnforce(interfaceRequests)
}

func getEnforcers(userId string) ([]*casbin.Enforcer, error) {
	permissions, _, err := getPermissionsAndRolesByUser(userId)
	if err != nil {
		return nil, err
	}

	allRoles, err := GetAllRoles(userId)
	if err != nil {
		return nil, err
	}

	for _, role := range allRoles {
		var permissionsByRole []*Permission
		permissionsByRole, err = GetPermissionsByRole(role)
		if err != nil {
			return nil, err
		}

		permissions = append(permissions, permissionsByRole...)
	}

	return getPermissionEnforcers(permissions)
}

func getPermissionEnforcers(permissions []*Permission) ([]*casbin.Enforcer, error) {
	var enforcers []*casbin.Enforcer
	for _, permission := range permissions {
		enforcer, err := getEnforcingPermissionEnforcer(permission)
		if err != nil {
			return nil, err
		}

		enforcers = append(enforcers, enforcer)
	}
	return enforcers, nil
}

func GetAllObjects(userId string) ([]string, error) {
	enforcers, err := getEnforcers(userId)
	if err != nil {
		return nil, err
	}

	res := []string{}
	for _, enforcer := range enforcers {
		items := enforcer.GetAllObjects()
		res = append(res, items...)
	}
	return res, nil
}

func GetAllActions(userId string) ([]string, error) {
	enforcers, err := getEnforcers(userId)
	if err != nil {
		return nil, err
	}

	res := []string{}
	for _, enforcer := range enforcers {
		items := enforcer.GetAllActions()
		res = append(res, items...)
	}
	return res, nil
}

func GetAllRoles(userId string) ([]string, error) {
	roles, err := GetRolesByUser(userId)
	if err != nil {
		return nil, err
	}

	res := []string{}
	for _, role := range roles {
		res = append(res, role.Name)
	}
	return res, nil
}

func GetBuiltInModel(modelText string) (model.Model, error) {
	if modelText == "" {
		modelText = `[request_definition]
r = sub, obj, act

[policy_definition]
p = sub, obj, act, eft, "", permissionId

[role_definition]
g = _, _

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = g(r.sub, p.sub) && r.obj == p.obj && r.act == p.act`
		return model.NewModelFromString(modelText)
	} else {
		cfg, err := config.NewConfigFromText(modelText)
		if err != nil {
			return nil, err
		}

		// load [policy_definition]
		policyDefinition := strings.Split(cfg.String("policy_definition::p"), ",")

		fieldsNum := len(policyDefinition)
		if fieldsNum > builtInMaxFields {
			return nil, fmt.Errorf("the maximum policy_definition field number cannot exceed %d, got %d", builtInMaxFields, fieldsNum)
		}

		// filled empty field with "" and V5 with "permissionId"
		if fieldsNum == builtInMaxFields {
			sixthField := strings.TrimSpace(policyDefinition[builtInMaxFields-1])
			if sixthField != "permissionId" {
				return nil, fmt.Errorf("when adding policies with permissions, the sixth field of policy_definition must be permissionId, got %s", policyDefinition[builtInMaxFields-1])
			}
		} else {
			needFill := builtInMaxFields - fieldsNum
			for i := 0; i < needFill-1; i++ {
				policyDefinition = append(policyDefinition, "")
			}
			policyDefinition = append(policyDefinition, "permissionId")
		}

		m, err := model.NewModelFromString(modelText)
		if err != nil {
			return nil, err
		}

		m.AddDef("p", "p", strings.Join(policyDefinition, ","))

		return m, err
	}
}
