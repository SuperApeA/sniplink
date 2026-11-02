package model

import "time"

type Link struct {
	ID         uint64     `gorm:"primaryKey;autoIncrement" json:"-"`
	Code       string     `gorm:"size:16;uniqueIndex:uk_code;not null;collate:utf8mb4_bin;comment:短码" json:"code"`
	URL        string     `gorm:"type:varchar(2048);not null;comment:原始长链接" json:"url"`
	ClickCount uint64     `gorm:"not null;default:0;comment:点击次数" json:"click_count"`
	Enabled    bool       `gorm:"not null;default:true;comment:是否启用(禁用后跳转视为不存在)" json:"enabled"`
	ExpiresAt  *time.Time `gorm:"index;comment:过期时间" json:"expires_at,omitempty"`
	UserID     uint64     `gorm:"index;not null;comment:创建短链的用户ID" json:"user_id"` // 标识这个短链归属哪个用户
	CreatedAt  time.Time  `gorm:"type:datetime(3);not null;comment:创建时间" json:"created_at"`
	UpdatedAt  time.Time  `gorm:"type:datetime(3);not null;comment:更新时间" json:"-"`
}

func (l *Link) IsExpired(now time.Time) bool {
	return l.ExpiresAt != nil && now.After(*l.ExpiresAt)
}
