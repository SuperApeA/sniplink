package service

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"sniplink/internal/model"
	"sniplink/internal/repository"
	"sniplink/internal/utils"
)

// AuthService 注册/登录业务逻辑。
// 数据访问全部在 repository 层，本层只负责：查重、密码哈希校验、
// 统一"凭证无效"语义（防用户名枚举）与 JWT 签发。
type AuthService struct {
	repo *repository.UserRepo
}

func NewAuthService(repo *repository.UserRepo) *AuthService {
	return &AuthService{repo: repo}
}

// Register 注册新用户：用户名查重 → 密码加盐哈希 → 落库。
// 返回的 user.PasswordHash 已哈希，调用方不得原样返回给前端。
func (s *AuthService) Register(ctx context.Context, username, password string) (*model.User, error) {
	exists, err := s.repo.ExistsByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrUserExists
	}

	hash, err := utils.HashPassword(password)
	if err != nil {
		return nil, ErrPasswordHash
	}

	user := &model.User{
		Username:     username,
		PasswordHash: hash,
	}
	if err := s.repo.Create(ctx, user); err != nil {
		return nil, ErrQueryDBFailed
	}
	return user, nil
}

// Login 校验凭证并签发 JWT。
// 用户不存在与密码错误统一返回 ErrInvalidCredentials，不泄露用户名是否注册。
// jwtSecret / jwtTTL 由调用方从配置注入，service 层不感知配置来源。
func (s *AuthService) Login(ctx context.Context, username, password, jwtSecret string, jwtTTL time.Duration) (string, error) {
	user, err := s.repo.FindByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrInvalidCredentials
		}
		return "", err
	}

	if !utils.CheckPasswordHash(password, user.PasswordHash) {
		return "", ErrInvalidCredentials
	}

	token, err := utils.GenerateToken(user.ID, jwtSecret, jwtTTL)
	if err != nil {
		return "", ErrTokenGeneration
	}
	return token, nil
}
