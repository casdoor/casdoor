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
	"strings"
	"time"

	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

type Agent struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`
	DisplayName string `xorm:"varchar(100)" json:"displayName"`

	Url         string `xorm:"varchar(500)" json:"url"`
	Token       string `xorm:"varchar(500)" json:"token"`
	Application string `xorm:"varchar(100) index" json:"application"`

	Description string `xorm:"varchar(500)" json:"description"`
	Manager     string `xorm:"varchar(100)" json:"manager"`
	IsForbidden bool   `json:"isForbidden"`
	// ExpireTime ends the agent's identity: after it, the agent can't get tokens, use connected accounts or call tools
	ExpireTime string `xorm:"varchar(100)" json:"expireTime"`

	// the A2A agent card that Casdoor publishes for the agent
	IsCardPublic      bool          `json:"isCardPublic"`
	Version           string        `xorm:"varchar(100)" json:"version"`
	ProtocolBinding   string        `xorm:"varchar(100)" json:"protocolBinding"`
	Skills            []*AgentSkill `xorm:"mediumtext" json:"skills"`
	InputModes        []string      `xorm:"varchar(500)" json:"inputModes"`
	OutputModes       []string      `xorm:"varchar(500)" json:"outputModes"`
	Streaming         bool          `json:"streaming"`
	PushNotifications bool          `json:"pushNotifications"`
	// AllowedCallers are the agents that may get tokens to call this agent, any agent or application when empty
	AllowedCallers []string `xorm:"mediumtext" json:"allowedCallers"`

	// Web Bot Auth: the agent signs its HTTP requests with this Ed25519 key, which Casdoor publishes in its directory
	EnableWebBotAuth bool   `json:"enableWebBotAuth"`
	WebBotAuthKey    string `xorm:"varchar(200)" json:"webBotAuthKey"`
	WebBotAuthKeyId  string `xorm:"varchar(100) index" json:"webBotAuthKeyId"`

	// Status tells whether the agent is "Active", "Disabled", "Expired" or "Orphaned" (its manager left)
	Status string `xorm:"-" json:"status"`
}

// GetInactiveReason says why the agent may not act, or "" when it may. A nil agent, an application that isn't an
// agent, may act.
func (agent *Agent) GetInactiveReason() string {
	if agent == nil {
		return ""
	}
	if agent.IsForbidden {
		return fmt.Sprintf("the agent: %s is disabled", agent.GetId())
	}
	if agent.isExpired() {
		return fmt.Sprintf("the agent: %s has expired", agent.GetId())
	}
	return ""
}

func (agent *Agent) isExpired() bool {
	if agent.ExpireTime == "" {
		return false
	}
	expireTime, err := time.Parse(time.RFC3339, agent.ExpireTime)
	return err == nil && time.Now().After(expireTime)
}

// extendAgentStatus fills the status of the agents, an agent whose manager is gone or disabled is orphaned
func extendAgentStatus(agents []*Agent) {
	managers := map[string]bool{}
	for _, agent := range agents {
		switch {
		case agent.IsForbidden:
			agent.Status = "Disabled"
		case agent.isExpired():
			agent.Status = "Expired"
		default:
			agent.Status = "Active"
			if agent.Manager == "" {
				continue
			}
			managerId := agent.Manager
			if !strings.Contains(managerId, "/") {
				managerId = util.GetId(agent.Owner, managerId)
			}
			isActive, ok := managers[managerId]
			if !ok {
				user, err := GetUser(managerId)
				isActive = err != nil || (user != nil && !user.IsForbidden && !user.IsDeleted)
				managers[managerId] = isActive
			}
			if !isActive {
				agent.Status = "Orphaned"
			}
		}
	}
}

// GetAgentByApplication returns the agent whose OAuth client is the application, the application's tokens and keys
// are then the agent's identity
func GetAgentByApplication(application string) (*Agent, error) {
	if application == "" {
		return nil, nil
	}

	agents := []*Agent{}
	err := ormer.Engine.Where("application = ?", application).Asc("created_time").Limit(1).Find(&agents)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return nil, nil
	}
	return agents[0], nil
}

func GetAgents(owner string) ([]*Agent, error) {
	agents := []*Agent{}
	err := ormer.Engine.Desc("created_time").Find(&agents, &Agent{Owner: owner})
	if err != nil {
		return nil, err
	}

	extendAgentStatus(agents)
	return agents, nil
}

func getAgent(owner string, name string) (*Agent, error) {
	agent := Agent{Owner: owner, Name: name}
	existed, err := ormer.Engine.Get(&agent)
	if err != nil {
		return nil, err
	}

	if existed {
		extendAgentStatus([]*Agent{&agent})
		return &agent, nil
	}
	return nil, nil
}

func GetAgent(id string) (*Agent, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	return getAgent(owner, name)
}

func UpdateAgent(id string, agent *Agent) (bool, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	oldAgent, err := getAgent(owner, name)
	if err != nil {
		return false, err
	} else if oldAgent == nil {
		return false, nil
	}
	agent.UpdatedTime = util.GetCurrentTime()
	if err = prepareAgent(agent); err != nil {
		return false, err
	}

	_, err = ormer.Engine.ID(core.PK{owner, name}).AllCols().Update(agent)
	if err != nil {
		return false, err
	}

	// the systems that trust the agent's tokens hear that it may no longer act, instead of waiting for them to expire
	if oldAgent.GetInactiveReason() == "" && agent.GetInactiveReason() != "" {
		onAgentDisabled(agent)
	}

	return true, nil
}

func AddAgent(agent *Agent) (bool, error) {
	if err := prepareAgent(agent); err != nil {
		return false, err
	}
	affected, err := ormer.Engine.Insert(agent)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func DeleteAgent(agent *Agent) (bool, error) {
	affected, err := ormer.Engine.ID(core.PK{agent.Owner, agent.Name}).Delete(&Agent{})
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func (agent *Agent) GetId() string {
	return fmt.Sprintf("%s/%s", agent.Owner, agent.Name)
}

func GetAgentCount(owner, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&Agent{})
}

func GetPaginationAgents(owner string, offset, limit int, field, value, sortField, sortOrder string) ([]*Agent, error) {
	agents := []*Agent{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&agents)
	if err != nil {
		return agents, err
	}

	extendAgentStatus(agents)
	return agents, nil
}
