package ai

import (
	"fmt"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
)

// schemaReady is the database that was already checked
var schemaReady atomic.Pointer[gorm.DB]

func ensureAISettingSchema() error {
	if invoker.Db == nil {
		return fmt.Errorf("db is nil")
	}
	if schemaReady.Load() == invoker.Db {
		return nil
	}
	if err := migrateAISetting(); err != nil {
		return err
	}
	schemaReady.Store(invoker.Db)
	return nil
}

func migrateAISetting() error {
	setting, migrator := &dbmodel.AISetting{}, invoker.Db.Migrator()
	if migrator.HasTable(setting) {
		// tables created by older versions have no proxy column
		if migrator.HasColumn(setting, "ProxyURLEncrypted") {
			return nil
		}
		err := migrator.AddColumn(setting, "ProxyURLEncrypted")
		if err != nil && migrator.HasColumn(setting, "ProxyURLEncrypted") {
			return nil // another replica was faster
		}
		return err
	}
	if invoker.Db.Name() != "mysql" {
		return migrator.AutoMigrate(setting)
	}
	return invoker.Db.Set("gorm:table_options", "ENGINE=InnoDB").AutoMigrate(&dbmodel.AISetting{})
}
