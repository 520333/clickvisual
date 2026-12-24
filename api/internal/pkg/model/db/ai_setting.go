package db

import (
	stderrors "errors"
	"strings"

	"github.com/gotomicro/cetus/x"
	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"
	"github.com/pkg/errors"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
)

const DefaultAISettingID = 1

type AISetting struct {
	BaseModel

	Enabled            int     `gorm:"column:enabled;type:tinyint(1);default:0" json:"enabled"`
	BaseURL            string  `gorm:"column:base_url;type:varchar(255)" json:"baseURL"`
	APIKeyEncrypted    string  `gorm:"column:api_key_encrypted;type:text" json:"-"`
	ProxyURLEncrypted  string  `gorm:"column:proxy_url_encrypted;type:text" json:"-"` // may contain a password
	Model              string  `gorm:"column:model;type:varchar(128)" json:"model"`
	TimeoutSeconds     int     `gorm:"column:timeout_seconds;type:int(11);default:5" json:"timeoutSeconds"`
	MaxInputBytes      int     `gorm:"column:max_input_bytes;type:int(11);default:32768" json:"maxInputBytes"`
	DefaultTemperature float64 `gorm:"column:default_temperature;type:decimal(4,2);default:0.2" json:"defaultTemperature"`
	DefaultMaxTokens   int     `gorm:"column:default_max_tokens;type:int(11);default:800" json:"defaultMaxTokens"`
	CreatorUid         int     `gorm:"column:creator_uid;type:int(11)" json:"creatorUid"`
	UpdaterUid         int     `gorm:"column:updater_uid;type:int(11)" json:"updaterUid"`
}

func (a *AISetting) TableName() string {
	return TableNameAISetting
}

func (a *AISetting) GetAPIKey() string {
	return decryptAISecret(a.APIKeyEncrypted)
}

func (a *AISetting) SetAPIKey(apiKey string) string {
	return encryptAISecret(apiKey)
}

func (a *AISetting) GetProxyURL() string {
	return decryptAISecret(a.ProxyURLEncrypted)
}

func (a *AISetting) SetProxyURL(proxyURL string) string {
	return encryptAISecret(proxyURL)
}

func aiSecretKey() (string, bool) {
	aesKey := econf.GetString("app.encryptionKey")
	return aesKey, len(aesKey) == 16 || len(aesKey) == 24 || len(aesKey) == 32
}

func decryptAISecret(value string) string {
	aesKey, ok := aiSecretKey()
	if value == "" || !ok {
		return value
	}
	res, err := x.AESDecrypt(value, aesKey)
	if err != nil {
		elog.Panic("aes decrypt error", zap.Error(err))
	}
	return res
}

func encryptAISecret(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	aesKey, ok := aiSecretKey()
	if !ok {
		return value
	}
	res, err := x.AESEncrypt(value, aesKey)
	if err != nil {
		elog.Panic("aes encrypt error", zap.Error(err))
	}
	return res
}

// AISettingInfo returns an empty setting (ID 0) when nothing was saved yet
func AISettingInfo(db *gorm.DB) (resp AISetting, err error) {
	err = db.Model(AISetting{}).Where("id = ?", DefaultAISettingID).First(&resp).Error
	if err != nil && !stderrors.Is(err, gorm.ErrRecordNotFound) {
		return resp, errors.Wrap(err, "load ai setting")
	}
	return resp, nil
}

func AISettingCreate(db *gorm.DB, data *AISetting) (err error) {
	if data.ID == 0 {
		data.ID = DefaultAISettingID
	}
	if err = db.Model(AISetting{}).Create(data).Error; err != nil {
		return errors.Wrap(err, "create ai setting")
	}
	return
}

func AISettingUpdate(db *gorm.DB, ups map[string]interface{}) (err error) {
	if err = db.Model(AISetting{}).Where("id = ?", DefaultAISettingID).Updates(ups).Error; err != nil {
		return errors.Wrap(err, "update ai setting")
	}
	return
}

// AISettingUpsert saves the whole setting. An empty APIKeyEncrypted keeps the current key.
func AISettingUpsert(uid int, data AISetting) (resp AISetting, err error) {
	current, err := AISettingInfo(invoker.Db)
	if err != nil {
		return resp, err
	}
	data.ID = DefaultAISettingID
	data.UpdaterUid = uid
	if current.ID == 0 {
		data.CreatorUid = uid
		row := data // gorm writes its column defaults into the row it creates
		if err = AISettingCreate(invoker.Db, &row); err != nil {
			return resp, err
		}
	}
	if data.APIKeyEncrypted == "" {
		data.APIKeyEncrypted = current.APIKeyEncrypted
	}
	// a map, because gorm skips the zero values of a struct: switching off or clearing would be lost
	if err = AISettingUpdate(invoker.Db, map[string]interface{}{
		"enabled":             data.Enabled,
		"base_url":            data.BaseURL,
		"api_key_encrypted":   data.APIKeyEncrypted,
		"proxy_url_encrypted": data.ProxyURLEncrypted,
		"model":               data.Model,
		"timeout_seconds":     data.TimeoutSeconds,
		"max_input_bytes":     data.MaxInputBytes,
		"default_temperature": data.DefaultTemperature,
		"default_max_tokens":  data.DefaultMaxTokens,
		"updater_uid":         data.UpdaterUid,
	}); err != nil {
		return resp, err
	}
	return AISettingInfo(invoker.Db)
}
