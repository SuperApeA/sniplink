package model

import "time"

// User 模型
//
// Email 用指针表示"可为空"：存量用户注册时没有邮箱，升级后必须保持 NULL。
// MySQL 唯一索引允许多个 NULL，因此不会因存量数据而迁移失败；
// 但绝不能改成 not null，否则存量行会全部冲突。
//
// EmailVerifiedAt 记录邮箱完成验证的时刻。本轮做的是"验证码注册即验证"，
// 该字段写入注册时间；后续若要支持"改绑邮箱需重新验证"，可复用它做判断。
type User struct {
	ID              uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Username        string     `gorm:"size:50;uniqueIndex;not null" json:"username"`
	Email           *string    `gorm:"size:255;uniqueIndex" json:"email,omitempty"`
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`
	PasswordHash    string     `gorm:"size:255;not null" json:"-"` // json:"-" 保证密码绝不返回给前端
	CreatedAt       time.Time  `json:"created_at"`
}
