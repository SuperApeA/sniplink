package repository

import (
	"context"

	"gorm.io/gorm"

	"sniplink/internal/model"
)

// UserRepo 用户数据访问。
//
// 约定：本层只做查询与写入，不做业务判断（是否冲突、是否放行为由 service 决定）。
// 邮箱相关查询一律接收"已规范化"的邮箱（小写、去首尾空格），由 service 层负责规范化：
// 生产 MySQL 的排序规则不区分大小写、测试用的 SQLite 区分，只有统一到代码层才一致。
type UserRepo struct {
	db *gorm.DB
}

func NewUserRepo(db *gorm.DB) *UserRepo { return &UserRepo{db: db} }

// ExistsByUsername 判断用户名是否已被注册。
func (r *UserRepo) ExistsByUsername(ctx context.Context, username string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.User{}).
		Where("username = ?", username).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ExistsByEmail 判断邮箱是否已被注册。
func (r *UserRepo) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.User{}).
		Where("email = ?", email).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// Create 新建用户（密码需由 service 层哈希后再传入）。
func (r *UserRepo) Create(ctx context.Context, user *model.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

// FindByUsername 按用户名取用户；未找到时返回 gorm.ErrRecordNotFound，
// 是否映射为"凭证无效"（防用户名枚举）由 service 层决定。
func (r *UserRepo) FindByUsername(ctx context.Context, username string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).
		Where("username = ?", username).
		First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// FindByEmail 按邮箱取用户。
func (r *UserRepo) FindByEmail(ctx context.Context, email string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).
		Where("email = ?", email).
		First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// FindByIdentifier 按"用户名或邮箱"取用户，供登录使用。
// 安全性依赖一条注册侧的硬约束：用户名一律不允许包含 '@'（见 service.Register）。
// 没有这条约束时，若 A 的用户名恰好等于 B 的邮箱，OR 查询可能取到错的人，
// 造成"用 A 的密码登进 B 的账号"这类串号事故。
//
// 邮箱分支显式写 LOWER(email) = ? 而不是 email = ?，三点理由：
// 1) 测试用的 SQLite 区分大小写，显式 LOWER 让测试与生产行为一致；
// 2) 语义不依赖数据库厂商的默认 collation；
// 3) 将来若有人把列改成 utf8mb4_bin，登录不会突然失效。
// 代价是该比较可能用不上索引；当前用户量级可忽略，量大时改为按 identifier
// 形态分流（含 @ 走邮箱、否则走用户名）做两次单条件查询。
func (r *UserRepo) FindByIdentifier(ctx context.Context, identifier string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).
		Where("username = ? OR LOWER(email) = ?", identifier, identifier).
		First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// FindByID 按主键取用户。改密码时用来校验旧密码。
func (r *UserRepo) FindByID(ctx context.Context, id uint64) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).
		Where("id = ?", id).
		First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// UpdatePassword 覆盖密码哈希。
//
// 用 Update 而不是 Save：Save 会把整个结构体写回，
// 若并发有别的字段变更（例如将来加 last_login_at），会互相覆盖。
// 这里只动 password_hash 一列，语义最小。
func (r *UserRepo) UpdatePassword(ctx context.Context, userID uint64, passwordHash string) error {
	return r.db.WithContext(ctx).
		Model(&model.User{}).
		Where("id = ?", userID).
		Update("password_hash", passwordHash).Error
}
