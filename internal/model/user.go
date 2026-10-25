package model

import "time"

// User 模型
type User struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Username     string    `gorm:"size:50;uniqueIndex;not null" json:"username"`
	PasswordHash string    `gorm:"size:255;not null" json:"-"` // json:"-" 保证密码绝不返回给前端
	CreatedAt    time.Time `json:"created_at"`
}
