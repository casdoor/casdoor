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

package main

import (
	"encoding/json"
	"fmt"

	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/casdoor/casdoor/authz"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/ee/tlsserver"
	"github.com/casdoor/casdoor/ee/tracing"
	"github.com/casdoor/casdoor/ldap"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/proxy"
	"github.com/casdoor/casdoor/radius"
	"github.com/casdoor/casdoor/routers"
	"github.com/casdoor/casdoor/service"
	"github.com/casdoor/casdoor/upgrade"
	"github.com/casdoor/casdoor/util"
)

func main() {
	if util.RunAsService(runServer) {
		return
	}

	runServer()
}

func runServer() {
	upgrade.CheckPendingUpgrade()

	web.BConfig.WebConfig.Session.SessionOn = true
	web.BConfig.WebConfig.Session.SessionName = "casdoor_session_id"
	if redisConfig := conf.GetRedisConfig(); redisConfig == nil {
		web.BConfig.WebConfig.Session.SessionProvider = routers.GetLazySessionProvider("file")
		web.BConfig.WebConfig.Session.SessionProviderConfig = "./tmp"
	} else {
		provider, providerConfig := redisConfig.GetSessionProvider()
		web.BConfig.WebConfig.Session.SessionProvider = routers.GetLazySessionProvider(provider)
		web.BConfig.WebConfig.Session.SessionProviderConfig = providerConfig
	}
	sessionCookieLifeTime := 3600 * 24 * 30
	if val, err := conf.GetConfigInt64("sessionCookieLifeTime"); err == nil && val > 0 {
		sessionCookieLifeTime = int(val)
	}
	web.BConfig.WebConfig.Session.SessionCookieLifeTime = sessionCookieLifeTime
	web.BConfig.WebConfig.Session.SessionGCMaxLifetime = int64(sessionCookieLifeTime)
	// web.BConfig.WebConfig.Session.SessionCookieSameSite = http.SameSiteNoneMode

	routers.InitAPI()
	unlockStartup := ee.LockClusterStartup()
	object.InitFlag()
	object.InitAdapter()
	object.CreateTables()

	object.InitDb()
	object.InitSetting()

	// Handle export command
	if object.ShouldExportData() {
		exportPath := object.GetExportFilePath()
		err := object.DumpToFile(exportPath)
		if err != nil {
			panic(fmt.Sprintf("Error exporting data to %s: %v", exportPath, err))
		}
		fmt.Printf("Data exported successfully to %s\n", exportPath)
		unlockStartup()
		return
	}

	ee.InitCluster()
	object.InitDefaultStorageProvider()
	object.InitLogProviders()
	object.InitLdapAutoSynchronizer()
	proxy.InitHttpClient()
	authz.InitApi()
	object.InitUserManager()
	object.InitFromFile()
	unlockStartup()
	object.InitCleanupTokens()
	object.InitCleanupRecords()
	object.InitCleanupDeviceAuthMap()
	object.InitSamlAssertionStore()
	object.InitExpirePermissions()
	object.InitUpdateSubscriptionStates()
	ee.InitSecurityPolicyJobs()
	ee.InitPrivilegedAccessJobs()
	ee.InitAccessReviewJobs()
	tracing.Init()

	object.InitSiteMap()
	if len(object.SiteMap) != 0 {
		object.InitRuleMap()
		object.StartMonitorSitesLoop()
	}

	util.SafeGoroutine(func() { object.RunSyncUsersJob() })

	// web.DelStaticPath("/static")
	// web.SetStaticPath("/assets", "web/build/assets")

	web.BConfig.WebConfig.DirectoryIndex = true
	if web.BConfig.RunMode == "dev" {
		web.SetStaticPath("/swagger", routers.GetSwaggerFolder())
	}
	web.SetStaticPath("/files", "files")
	// https://studygolang.com/articles/2303
	web.InsertFilter("*", web.BeforeStatic, routers.TracingFilter)
	web.InsertFilter(service.ForwardAuthPath, web.BeforeStatic, routers.ForwardAuthFilter)
	web.InsertFilter(service.ForwardAuthPath+"/*", web.BeforeStatic, routers.ForwardAuthFilter)
	web.InsertFilter("*", web.BeforeStatic, routers.RequestBodyFilter)
	web.InsertFilter("*", web.BeforeStatic, routers.ContentTypeFilter)
	web.InsertFilter("*", web.BeforeStatic, routers.UploadedFileFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.SessionCookieFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.StaticFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.AutoSigninFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.CorsFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.TimeoutFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.NotFoundApiFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.ApiFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.PrometheusFilter)
	web.InsertFilter("*", web.BeforeRouter, routers.RecordMessage)
	web.InsertFilter("*", web.BeforeRouter, routers.FieldValidationFilter)
	web.InsertFilter("*", web.AfterExec, routers.AfterRecordMessage, web.WithReturnOnOutput(false))
	web.InsertFilter("*", web.FinishRouter, routers.TracingEndFilter, web.WithReturnOnOutput(false))

	var logAdapter string
	logConfigMap := make(map[string]interface{})
	err := json.Unmarshal([]byte(conf.GetConfigString("logConfig")), &logConfigMap)
	if err != nil {
		panic(err)
	}
	_, ok := logConfigMap["adapter"]
	if !ok {
		logAdapter = "file"
	} else {
		logAdapter = logConfigMap["adapter"].(string)
	}
	if logAdapter == "console" {
		logs.Reset()
	}
	err = logs.SetLogger(logAdapter, conf.GetConfigString("logConfig"))
	if err != nil {
		panic(err)
	}

	port := web.AppConfig.DefaultInt("httpport", 8000)
	// logs.SetLevel(logs.LevelInformational)
	logs.SetLogFuncCall(false)

	err = util.StopOldInstance(port)
	if err != nil {
		panic(err)
	}

	go ldap.StartLdapServer()
	go radius.StartRadiusServer()
	go object.ClearThroughputPerSecond()

	// Start webhook delivery worker
	object.StartWebhookDeliveryWorker()
	ee.StartProvisioningWorker()

	if len(object.SiteMap) != 0 {
		service.Start()
	}

	tlsserver.Start(port, routers.RequestPathMiddleware)

	web.RunWithMiddleWares(fmt.Sprintf(":%v", port), routers.RequestPathMiddleware)
}
