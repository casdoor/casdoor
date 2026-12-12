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
	"database/sql"
	"flag"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/beego/beego/v2/server/web"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/util"
	xormadapter "github.com/casdoor/xorm-adapter/v3"
	_ "github.com/go-sql-driver/mysql"  // db = mysql
	_ "github.com/lib/pq"               // db = postgres
	_ "github.com/microsoft/go-mssqldb" // db = mssql
	"github.com/xorm-io/xorm"
	"github.com/xorm-io/xorm/core"
	"github.com/xorm-io/xorm/names"
	_ "modernc.org/sqlite" // db = sqlite
)

const (
	defaultConfigPath     = "conf/app.conf"
	defaultExportFilePath = "init_data_dump.json"
)

var (
	ormer          *Ormer = nil
	createDatabase        = true
	configPath            = defaultConfigPath
	exportData            = false
	exportFilePath        = defaultExportFilePath
)

func InitFlag() {
	createDatabasePtr := flag.Bool("createDatabase", false, "true if you need to create database")
	configPathPtr := flag.String("config", defaultConfigPath, "set it to \"/your/path/app.conf\" if your config file is not in: \"/conf/app.conf\"")
	exportDataPtr := flag.Bool("export", false, "export database to JSON file and exit (use -exportPath to specify custom location)")
	exportFilePathPtr := flag.String("exportPath", defaultExportFilePath, "path to the exported data file (used with -export)")
	flag.Parse()

	createDatabase = *createDatabasePtr
	configPath = *configPathPtr
	exportData = *exportDataPtr
	exportFilePath = *exportFilePathPtr

	// Load beego config from the specified config path
	err := web.LoadAppConfig("ini", configPath)
	if err != nil {
		panic(fmt.Sprintf("failed to load config from %s: %v", configPath, err))
	}
}

func ShouldExportData() bool {
	return exportData
}

func GetExportFilePath() string {
	return exportFilePath
}

func InitConfig() {
	err := web.LoadAppConfig("ini", "../conf/app.conf")
	if err != nil {
		panic(err)
	}

	web.BConfig.WebConfig.Session.SessionOn = true

	InitAdapter()
	CreateTables()
}

func InitAdapter() {
	if conf.GetConfigString("driverName") == "" {
		if !util.FileExist(configPath) {
			dir, err := os.Getwd()
			if err != nil {
				panic(err)
			}
			dir = strings.ReplaceAll(dir, "\\", "/")
			panic(fmt.Sprintf("The Casdoor config file: \"app.conf\" was not found, it should be placed at: \"%s/conf/app.conf\"", dir))
		}
	}

	if createDatabase {
		err := createDatabaseForPostgres(conf.GetConfigString("driverName"), conf.GetConfigDataSourceName(), conf.GetConfigString("dbName"))
		if err != nil {
			panic(err)
		}
	}

	var err error
	ormer, err = NewAdapter(conf.GetConfigString("driverName"), conf.GetConfigDataSourceName(), conf.GetConfigString("dbName"))
	if err != nil {
		panic(err)
	}

	tableNamePrefix := conf.GetConfigString("tableNamePrefix")
	tbMapper := names.NewPrefixMapper(names.SnakeMapper{}, tableNamePrefix)
	ormer.Engine.SetTableMapper(tbMapper)
}

func CreateTables() {
	if createDatabase {
		err := ormer.CreateDatabase()
		if err != nil {
			panic(err)
		}
	}

	ormer.createTable()
}

// Ormer represents the MySQL adapter for policy storage.
type Ormer struct {
	driverName     string
	dataSourceName string
	dbName         string
	Db             *sql.DB
	Engine         *xorm.Engine
}

// finalizer is the destructor for Ormer.
func finalizer(a *Ormer) {
	if a.Engine != nil {
		err := a.Engine.Close()
		if err != nil {
			panic(err)
		}
		a.Engine = nil
	}

	if a.Db != nil {
		err := a.Db.Close()
		if err != nil {
			panic(err)
		}
		a.Db = nil
	}
}

// NewAdapter is the constructor for Ormer.
func NewAdapter(driverName string, dataSourceName string, dbName string) (*Ormer, error) {
	a := &Ormer{}
	a.driverName = driverName
	a.dataSourceName = dataSourceName
	a.dbName = dbName

	// Open the DB, create it if not existed.
	err := a.open()
	if err != nil {
		return nil, err
	}

	// Call the destructor when the object is released.
	runtime.SetFinalizer(a, finalizer)

	return a, nil
}

// NewAdapterFromDb is the constructor for Ormer.
func NewAdapterFromDb(driverName string, dataSourceName string, dbName string, db *sql.DB) (*Ormer, error) {
	a := &Ormer{}
	a.driverName = driverName
	a.dataSourceName = dataSourceName
	a.dbName = dbName
	a.Db = db

	// Open the DB, create it if not existed.
	err := a.openFromDb(a.Db)
	if err != nil {
		return nil, err
	}

	// Call the destructor when the object is released.
	runtime.SetFinalizer(a, finalizer)

	return a, nil
}

func refineDataSourceNameForPostgres(dataSourceName string) string {
	reg := regexp.MustCompile(`dbname=[^ ]+\s*`)
	return reg.ReplaceAllString(dataSourceName, "dbname=postgres")
}

func createDatabaseForPostgres(driverName string, dataSourceName string, dbName string) error {
	if driverName == "postgres" {
		db, err := sql.Open(driverName, refineDataSourceNameForPostgres(dataSourceName))
		if err != nil {
			return err
		}
		defer db.Close()

		_, err = db.Exec(fmt.Sprintf("CREATE DATABASE \"%s\";", dbName))
		if err != nil {
			if !strings.Contains(err.Error(), "already exists") {
				return err
			}
		}
		schema := util.GetValueFromDataSourceName("search_path", dataSourceName)
		if schema != "" {
			db, err = sql.Open(driverName, dataSourceName)
			if err != nil {
				return err
			}
			defer db.Close()

			_, err = db.Exec(fmt.Sprintf("CREATE SCHEMA %s;", schema))
			if err != nil {
				if !strings.Contains(err.Error(), "already exists") {
					return err
				}
			}
		}

		return nil
	} else {
		return nil
	}
}

func (a *Ormer) CreateDatabase() error {
	if a.driverName == "postgres" {
		return nil
	}

	engine, err := xorm.NewEngine(a.driverName, a.dataSourceName)
	if err != nil {
		return err
	}
	defer engine.Close()

	_, err = engine.Exec(fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s default charset utf8mb4 COLLATE utf8mb4_general_ci", a.dbName))
	return err
}

func setPostgresSchema(engine *xorm.Engine, dataSourceName string) error {
	schema := util.GetValueFromDataSourceName("search_path", dataSourceName)
	if schema != "" {
		engine.SetSchema(schema)
		return nil
	}

	// xorm assumes "public" otherwise, but CREATE TABLE follows the connection's search_path
	results, err := engine.Query("SELECT current_schema() AS schema")
	if err != nil {
		return err
	}
	if len(results) == 0 {
		return nil
	}

	schema = string(results[0]["schema"])
	if schema != "" && schema != "public" {
		engine.SetSchema(schema)
	}
	return nil
}

func (a *Ormer) open() error {
	dataSourceName := a.dataSourceName + a.dbName
	if a.driverName != "mysql" {
		dataSourceName = a.dataSourceName
	}

	driverName := a.driverName
	if driverName == "sqlite3" {
		driverName = "sqlite"
	}
	engine, err := xorm.NewEngine(driverName, dataSourceName)
	if err != nil {
		return err
	}

	if a.driverName == "postgres" {
		err = setPostgresSchema(engine, dataSourceName)
		if err != nil {
			return err
		}
	}

	a.Engine = engine
	return nil
}

func (a *Ormer) openFromDb(db *sql.DB) error {
	dataSourceName := a.dataSourceName + a.dbName
	if a.driverName != "mysql" {
		dataSourceName = a.dataSourceName
	}

	xormDb := core.FromDB(db)

	driverName := a.driverName
	if driverName == "sqlite3" {
		driverName = "sqlite"
	}
	engine, err := xorm.NewEngineWithDB(driverName, dataSourceName, xormDb)
	if err != nil {
		return err
	}

	if a.driverName == "postgres" {
		err = setPostgresSchema(engine, dataSourceName)
		if err != nil {
			return err
		}
	}

	a.Engine = engine
	return nil
}

func (a *Ormer) close() {
	runtime.SetFinalizer(a, nil)
	finalizer(a)
}

func (a *Ormer) createTable() {
	showSql := conf.GetConfigBool("showSql")
	a.Engine.ShowSQL(showSql)

	err := a.sync(new(Organization))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Group))
	if err != nil {
		panic(err)
	}

	hasLegacyContacts, err := a.isColumnMissing(new(User), "legacy_email")
	if err != nil {
		panic(err)
	}

	err = a.sync(new(User))
	if err != nil {
		panic(err)
	}

	if hasLegacyContacts {
		err = a.keepLegacyContacts()
		if err != nil {
			panic(err)
		}
	}

	err = a.sync(new(Invitation))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Application))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Provider))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Resource))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Cert))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Key))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Role))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Permission))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Model))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Adapter))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Enforcer))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Session))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Flow), new(FlowRun), new(Device))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(McpRecord))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(VaultCredential), new(CibaRequest), new(SsfStream), new(TraceTaint), new(SsfReceiver), new(SsfReceivedEvent))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Token))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Product))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Payment))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Order))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Plan))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Pricing))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Subscription))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Transaction))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Coupon))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(CouponUsage))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Integration))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Syncer))
	if err != nil {
		panic(err)
	}

	err = a.dropLegacyMigrationTable()
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Migration))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Record))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Webhook))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(WebhookEvent))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(VerificationRecord))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(MfaTotpStep))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(MfaStepUp))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(MagicLink))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Ldap))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(RadiusAccounting))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(RadiusClient))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(xormadapter.CasbinRule))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Form))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Ticket))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Agent))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Server))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Entry))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Site))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Rule))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(ThirdPartyLink))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(PasswordHistory))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(SamlSession))
	if err != nil {
		panic(err)
	}

	err = a.sync(new(Setting))
	if err != nil {
		panic(err)
	}

	for _, table := range editionTables {
		err = a.sync(table)
		if err != nil {
			panic(err)
		}
	}
}

// sync creates or updates the tables of the beans, and also widens the varchar or smaller text columns of a MySQL
// database whose fields are larger text types now, which Sync2 leaves as they are, so that an old database does
// not reject long values with "Data too long for column"
func (a *Ormer) sync(beans ...interface{}) error {
	err := a.Engine.Sync2(beans...)
	if err != nil || a.driverName != "mysql" {
		return err
	}

	for _, bean := range beans {
		table, err := a.Engine.TableInfo(bean)
		if err != nil {
			return err
		}

		tableName := a.Engine.TableName(bean)
		currentTypes := map[string]string{}
		rows, err := a.Engine.DB().Query("SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ?", tableName)
		if err != nil {
			fmt.Printf("sync() error: failed to read the columns of %s: %v\n", tableName, err)
			continue
		}
		for rows.Next() {
			var name, dataType string
			err = rows.Scan(&name, &dataType)
			if err != nil {
				rows.Close()
				return err
			}
			currentTypes[strings.ToLower(name)] = strings.ToUpper(dataType)
		}
		rows.Close()

		for _, col := range table.Columns() {
			expected := getTextTypeRank(col.SQLType.Name)
			current, ok := currentTypes[strings.ToLower(col.Name)]
			if expected == 0 || !ok || getTextTypeRank(current) >= expected {
				continue
			}

			_, err = a.Engine.Exec(a.Engine.Dialect().ModifyColumnSQL(a.Engine.Quote(tableName), col))
			if err != nil {
				fmt.Printf("sync() error: failed to widen column %s.%s from %s to %s: %v\n", tableName, col.Name, current, col.SQLType.Name, err)
			}
		}
	}
	return nil
}

func getTextTypeRank(sqlType string) int {
	switch strings.ToUpper(sqlType) {
	case "VARCHAR", "CHAR":
		return 1
	case "TINYTEXT":
		return 2
	case "TEXT":
		return 3
	case "MEDIUMTEXT":
		return 4
	case "LONGTEXT":
		return 5
	}
	return 0
}

// isColumnMissing reports whether the table of the bean exists but doesn't have the column yet
func (a *Ormer) isColumnMissing(bean interface{}, column string) (bool, error) {
	exist, err := a.Engine.IsTableExist(bean)
	if err != nil || !exist {
		return false, err
	}

	rows, err := a.Engine.DB().Query(fmt.Sprintf("SELECT * FROM %s WHERE 1 = 0", a.Engine.Quote(a.Engine.TableName(bean, true))))
	if err != nil {
		return false, err
	}
	columns, err := rows.Columns()
	rows.Close()
	if err != nil {
		return false, err
	}

	for _, c := range columns {
		if strings.EqualFold(c, column) {
			return false, nil
		}
	}
	return true, nil
}

// keepLegacyContacts runs once when the user table gets the legacy contact columns: the phone and email every
// existing user has are kept there and count as verified for the contact a sign-in provider requires
func (a *Ormer) keepLegacyContacts() error {
	_, err := a.Engine.Exec(fmt.Sprintf("UPDATE %s SET legacy_email = email, legacy_phone = phone", a.Engine.Quote(a.Engine.TableName(new(User), true))))
	return err
}

// the "migration" table of the schema migrator removed in 2023 is keyed by an "id" column and is no longer used,
// it is dropped so that the table of the migrations from other identity systems can take its name
func (a *Ormer) dropLegacyMigrationTable() error {
	exist, err := a.Engine.IsTableExist(new(Migration))
	if err != nil || !exist {
		return err
	}

	rows, err := a.Engine.DB().Query(fmt.Sprintf("SELECT * FROM %s WHERE 1 = 0", a.Engine.Quote(a.Engine.TableName(new(Migration), true))))
	if err != nil {
		return err
	}
	columns, err := rows.Columns()
	rows.Close()
	if err != nil {
		return err
	}

	hasId, hasOwner := false, false
	for _, column := range columns {
		hasId = hasId || strings.EqualFold(column, "id")
		hasOwner = hasOwner || strings.EqualFold(column, "owner")
	}
	if !hasId || hasOwner {
		return nil
	}
	return a.Engine.DropTables(new(Migration))
}

func init() {
	util.GetColumnMaxLength = getColumnMaxLength
}

var (
	columnMaxLengths     map[string]int
	columnMaxLengthsOnce sync.Once
)

// getColumnMaxLength is the length of a column in the database, or 0 when the tables give the column different lengths
func getColumnMaxLength(column string) int {
	columnMaxLengthsOnce.Do(func() {
		columnMaxLengths = map[string]int{}
		if ormer == nil {
			return
		}
		tables, err := ormer.Engine.DBMetas()
		if err != nil {
			return
		}
		for _, table := range tables {
			for _, col := range table.Columns() {
				length, ok := columnMaxLengths[col.Name]
				if ok && length != int(col.Length) {
					columnMaxLengths[col.Name] = 0
					continue
				}
				columnMaxLengths[col.Name] = int(col.Length)
			}
		}
	})
	return columnMaxLengths[column]
}
