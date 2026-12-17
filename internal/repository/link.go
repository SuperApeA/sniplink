package repository

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"sniplink/internal/model"
)

type LinkRepo struct {
	db *gorm.DB
}

func NewLinkRepo(db *gorm.DB) *LinkRepo { return &LinkRepo{db: db} }

func (r *LinkRepo) Create(ctx context.Context, link *model.Link) error {
	return r.db.WithContext(ctx).Create(link).Error
}

func (r *LinkRepo) FindByCode(ctx context.Context, code string) (*model.Link, error) {
	var l model.Link
	if err := r.db.WithContext(ctx).Where("code = ?", code).First(&l).Error; err != nil {
		return nil, err
	}
	return &l, nil
}

// LinkListQuery 链接列表查询条件（分页/筛选/搜索/排序）。
// Status 取值 all|active|disabled|expired，语义与前端标签页一致：
//   active   = 启用且未过期
//   disabled = 停用（无论是否过期）
//   expired  = 已过期（无论是否启用，可能与其他状态重叠）
type LinkListQuery struct {
	UserID   uint64
	Status   string
	Search   string // 匹配 code / url 子串，大小写不敏感
	Sort     string // newest=创建时间倒序，clicks=点击数倒序
	Page     int    // 从 1 开始
	PageSize int
}

// buildListQuery 组装 status/search 的公共 WHERE 条件。
// 每次调用重建——GORM 的语句会累积条件，复用同一个 *gorm.DB 会导致 COUNT 和
// Find 互相污染（经典坑），这里以函数边界强制隔离。
func buildListQuery(db *gorm.DB, q LinkListQuery) *gorm.DB {
	db = db.Where("user_id = ?", q.UserID)
	now := time.Now()
	switch q.Status {
	case "active":
		db = db.Where("enabled = ? AND (expires_at IS NULL OR expires_at > ?)", true, now)
	case "disabled":
		db = db.Where("enabled = ?", false)
	case "expired":
		db = db.Where("expires_at IS NOT NULL AND expires_at <= ?", now)
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		like := "%" + s + "%"
		db = db.Where("(code LIKE ? OR url LIKE ?)", like, like)
	}
	return db
}

// ListByUserPage 分页查询某用户的短链，返回当前页数据与筛选后总数。
// COUNT 与取数各自重建条件，避免 GORM 语句复用导致的条件累积。
func (r *LinkRepo) ListByUserPage(ctx context.Context, q LinkListQuery) ([]model.Link, int64, error) {
	var total int64
	if err := buildListQuery(r.db.WithContext(ctx), q).
		Model(&model.Link{}).
		Count(&total).Error; err != nil {
		return nil, 0, err
	}

	order := "created_at DESC"
	if q.Sort == "clicks" {
		order = "click_count DESC, created_at DESC" // 同点击数按创建时间稳定排序
	}

	var links []model.Link
	err := buildListQuery(r.db.WithContext(ctx), q).
		Order(order).
		Limit(q.PageSize).
		Offset((q.Page - 1) * q.PageSize).
		Find(&links).Error
	if err != nil {
		return nil, 0, err
	}
	return links, total, nil
}

// OverviewByUser 一次条件聚合拿到标签计数与总点击。
// COALESCE 兜住空用户的 SUM=NULL；now 由参数传入以兼容 SQLite 测试库（无 NOW() 函数）。
func (r *LinkRepo) OverviewByUser(ctx context.Context, userID uint64) (model.LinkOverview, error) {
	var o model.LinkOverview
	now := time.Now()
	err := r.db.WithContext(ctx).
		Model(&model.Link{}).
		Select(
			"COUNT(*) AS all_count, "+
				"COALESCE(SUM(CASE WHEN enabled = ? AND (expires_at IS NULL OR expires_at > ?) THEN 1 ELSE 0 END), 0) AS active_count, "+
				"COALESCE(SUM(CASE WHEN enabled = ? THEN 1 ELSE 0 END), 0) AS disabled_count, "+
				"COALESCE(SUM(CASE WHEN expires_at IS NOT NULL AND expires_at <= ? THEN 1 ELSE 0 END), 0) AS expired_count, "+
				"COALESCE(SUM(click_count), 0) AS clicks_sum",
			true, now, false, now,
		).
		Where("user_id = ?", userID).
		Scan(&o).Error
	return o, err
}

// TopByUser 点击数最高的 N 条（控制台"最受欢迎"榜）。同点击数按创建时间稳定排序。
func (r *LinkRepo) TopByUser(ctx context.Context, userID uint64, limit int) ([]model.Link, error) {
	var links []model.Link
	err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("click_count DESC, created_at DESC").
		Limit(limit).
		Find(&links).Error
	return links, err
}

func (r *LinkRepo) IncrClick(ctx context.Context, code string, delta int64) error {
	return r.db.WithContext(ctx).
		Model(&model.Link{}).
		Where("code = ?", code).
		UpdateColumn("click_count", gorm.Expr("click_count + ?", delta)).Error
}

// SetEnabledByCode 更新短链启用状态。
// 注意：不检查 RowsAffected——把已处于目标状态的行再更新一次时,
// MySQL 返回 affected=0,并不代表行不存在;存在性与归属校验由 handler 层先行完成。
func (r *LinkRepo) SetEnabledByCode(ctx context.Context, code string, enabled bool) error {
	return r.db.WithContext(ctx).
		Model(&model.Link{}).
		Where("code = ?", code).
		Update("enabled", enabled).Error
}

func (r *LinkRepo) DeleteByCode(ctx context.Context, code string) error {
	return r.db.WithContext(ctx).Where("code = ?", code).Delete(&model.Link{}).Error
}

// DeleteExpired 供定时任务清理过期链接(本项目未接调度器,可自行用 cron 调用)
func (r *LinkRepo) DeleteExpired(ctx context.Context, limit int) (int64, error) {
	res := r.db.WithContext(ctx).
		Where("expires_at IS NOT NULL AND expires_at < ?", time.Now()).
		Limit(limit).
		Delete(&model.Link{})
	return res.RowsAffected, res.Error
}
