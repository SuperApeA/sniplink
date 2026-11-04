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

// LinkOverview 用户的链接聚合概览：标签页计数与总点击。
// 语义与前端标签页一致：active=启用且未过期；disabled=停用（无论是否过期）；
// expired=已过期（无论是否启用）——expired 与 disabled 可能重叠。
type LinkOverview struct {
	AllCount      int64  `json:"all"`
	ActiveCount   int64  `json:"active"`
	DisabledCount int64  `json:"disabled"`
	ExpiredCount  int64  `json:"expired"`
	ClicksSum     int64  `json:"clicks"`
	// Top 由 service 层单独查询填充（overview 接口专用），不映射任何 SQL 列。
	// 必须显式 gorm:"-"：否则 GORM 把 []Link 当作缺外键的关联字段，Scan 直接报错。
	Top []Link `json:"top,omitempty" gorm:"-"`
}
