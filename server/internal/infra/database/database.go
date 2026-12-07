package database

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open 按配置打开数据库连接并安装多租户拦截。
func Open(cfg config.DBConfig) (*gorm.DB, error) {
	return OpenDSN(cfg.Driver, cfg.DSN)
}

// HasIndex 判断表上是否已有指定索引。
func HasIndex(db *gorm.DB, table, name string) (bool, error) {
	query := "SELECT COUNT(1) FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name = ?"
	switch db.Dialector.Name() {
	case "mysql":
		query = "SELECT COUNT(1) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?"
	case "postgres":
		query = "SELECT COUNT(1) FROM pg_indexes WHERE schemaname = current_schema() AND tablename = ? AND indexname = ?"
	}
	var count int64
	if err := db.Raw(query, table, name).Scan(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// DropIndexIfExists 删除索引；MySQL 不支持 DROP INDEX IF EXISTS，需先查询。
func DropIndexIfExists(db *gorm.DB, table, name string) error {
	exists, err := HasIndex(db, table, name)
	if err != nil || !exists {
		return err
	}
	if db.Dialector.Name() == "mysql" {
		return db.Exec("DROP INDEX " + name + " ON " + table).Error
	}
	return db.Exec("DROP INDEX IF EXISTS " + name).Error
}

// CreateIndexIfNotExists 创建索引；MySQL 不支持 CREATE INDEX IF NOT EXISTS，需先查询。
func CreateIndexIfNotExists(db *gorm.DB, table, name, columns string, unique bool) error {
	exists, err := HasIndex(db, table, name)
	if err != nil || exists {
		return err
	}
	kind := "INDEX"
	if unique {
		kind = "UNIQUE INDEX"
	}
	return db.Exec("CREATE " + kind + " " + name + " ON " + table + "(" + columns + ")").Error
}

// stripTextDefaults 去掉 MySQL 建表语句中 TEXT 列的 '{}'/'[]' 默认值，
// 以兼容不支持 TEXT 默认值的 MySQL 版本（8.0.13 之前）。
func stripTextDefaults(tx *gorm.DB) {
	sql := tx.Statement.SQL.String()
	if !strings.Contains(sql, "DEFAULT '{}'") && !strings.Contains(sql, "DEFAULT '[]'") {
		return
	}
	sql = strings.ReplaceAll(sql, " DEFAULT '{}'", "")
	sql = strings.ReplaceAll(sql, " DEFAULT '[]'", "")
	tx.Statement.SQL.Reset()
	tx.Statement.SQL.WriteString(sql)
}

// OpenDSN 打开指定驱动的连接（租户独立库复用同一套配置）。
func OpenDSN(driver, dsn string) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch driver {
	case "postgres":
		dialector = postgres.Open(dsn)
	case "mysql":
		dialector = mysql.Open(dsn)
	case "sqlite":
		// 内存库（测试常用）无需落盘目录，避免在包目录下产生空的 data 目录。
		if !strings.Contains(dsn, "mode=memory") && !strings.Contains(dsn, ":memory:") {
			if err := os.MkdirAll("data", 0o755); err != nil {
				return nil, err
			}
		}
		dialector = sqlite.Open(dsn)
	default:
		return nil, fmt.Errorf("unsupported db driver %q", driver)
	}

	gormLogger := logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
		SlowThreshold:             500 * time.Millisecond,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
		Colorful:                  false,
	})

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger:                 gormLogger,
		SkipDefaultTransaction: true,
		NowFunc:                func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}

	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(50)
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetConnMaxLifetime(time.Hour)
	}

	if driver == "mysql" {
		// MySQL 8.0.13 之前不允许 BLOB/TEXT/JSON 列声明默认值，而模型中的
		// JSON 文本字段统一带 default:'{}'/'[]'。GORM 会把字符串默认值解析到
		// DefaultValueInterface，插入时显式写入，因此这里仅在 DDL 阶段去掉默认值，
		// 不改变其它数据库的行为。
		if err := db.Callback().Raw().Before("gorm:raw").Register("mysql:strip_text_defaults", stripTextDefaults); err != nil {
			return nil, err
		}
	}

	if err := InstallTenancy(db); err != nil {
		return nil, err
	}
	return db, nil
}
