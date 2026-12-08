package commercial

import "time"

// License 记录本实例从官方市场兑换获得的商业授权。
// 一个授权只绑定一个域名；市场生成一对独立的 Ed25519 公私钥，公钥作为授权标识。
type License struct {
	ID           string     `gorm:"primaryKey;size:40" json:"id"`
	LicenseNo    string     `gorm:"size:64;not null;default:''" json:"licenseNo"`
	PublicKey    string     `gorm:"size:128;not null;default:''" json:"publicKey"`
	PrivateKey   string     `gorm:"size:255;not null;default:''" json:"privateKey"`
	Fingerprint  string     `gorm:"size:64;not null;default:''" json:"fingerprint"`
	Domain       string     `gorm:"size:190;not null;default:''" json:"domain"`
	DurationDays int        `gorm:"not null;default:0" json:"durationDays"`
	StartedAt    time.Time  `json:"startedAt"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	Status       string     `gorm:"size:16;not null;default:'active'" json:"status"`
	RedeemCode   string     `gorm:"size:32;not null;default:''" json:"redeemCode"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// TableName 固定表名，避免 GORM 使用过于宽泛的默认名。
func (License) TableName() string { return "commercial_licenses" }
