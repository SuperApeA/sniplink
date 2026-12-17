CREATE TABLE IF NOT EXISTS `link` (
    `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
    `code` varchar(16) COLLATE utf8mb4_bin NOT NULL COMMENT '短码',
    `url` varchar(2048) NOT NULL COMMENT '原始长链接',
    `click_count` bigint unsigned NOT NULL DEFAULT '0' COMMENT '点击次数',
    `enabled` tinyint(1) NOT NULL DEFAULT '1' COMMENT '是否启用(禁用后跳转视为不存在)',
    `expires_at` datetime(3) DEFAULT NULL COMMENT '过期时间',
    `user_id` bigint unsigned NOT NULL COMMENT '创建短链的用户ID',
    `created_at` datetime(3) NOT NULL COMMENT '创建时间',
    `updated_at` datetime(3) NOT NULL COMMENT '更新时间',
    PRIMARY KEY (`id`),
    UNIQUE KEY `uk_code` (`code`),
    KEY `idx_expires_at` (`expires_at`),
    KEY `idx_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='短链信息表';

-- 存量表升级(2026-11 新增 enabled 字段；MySQL 不支持 ADD COLUMN IF NOT EXISTS，重复执行会报重复列，忽略即可)：
-- ALTER TABLE `link` ADD COLUMN `enabled` tinyint(1) NOT NULL DEFAULT '1' COMMENT '是否启用(禁用后跳转视为不存在)';

-- 演示短链：前端首页的剪断动画会动态展示「当前访问域名/snip」，本种子保证该短码真实可跳转。
-- INSERT IGNORE 保证幂等，重复执行不会报错也不会覆盖已有数据；
-- 不指定 enabled/click_count，分别走列默认值 1/0；user_id=0 表示站点官方演示链接。
-- 存量库想立即生效，可整文件重放或单独执行本条。
INSERT IGNORE INTO `link` (`code`, `url`, `user_id`, `created_at`, `updated_at`)
VALUES ('snip', 'https://bilibili.com/video/BV1GJ411x7h7?share_source=copy_web', 0, NOW(3), NOW(3));

CREATE TABLE IF NOT EXISTS `user` (
    `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
    `username` varchar(50) NOT NULL COMMENT '用户名',
    `email` varchar(255) DEFAULT NULL COMMENT '邮箱，可为空（存量用户无邮箱）',
    `email_verified_at` datetime(3) DEFAULT NULL COMMENT '邮箱完成验证的时间，NULL 表示未验证',
    `password_hash` varchar(255) NOT NULL COMMENT '密码哈希',
    `created_at` datetime(3) DEFAULT NULL COMMENT '创建时间',
    PRIMARY KEY (`id`),
    UNIQUE KEY `idx_users_username` (`username`),
    UNIQUE KEY `uk_user_email` (`email`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='用户表';

-- 存量表升级（2026-12 新增邮箱注册；MySQL 不支持 ADD COLUMN IF NOT EXISTS，重复执行会报重复列/重复索引，忽略即可）：
-- 执行顺序不可颠倒：先加列，再加唯一索引。
-- email 必须允许 NULL：存量用户没有邮箱，NOT NULL 会导致加列直接失败；
-- 而 MySQL 唯一索引允许多个 NULL，所以存量行不会互相冲突。
-- ALTER TABLE `user`
--     ADD COLUMN `email` varchar(255) DEFAULT NULL COMMENT '邮箱，可为空（存量用户无邮箱）',
--     ADD COLUMN `email_verified_at` datetime(3) DEFAULT NULL COMMENT '邮箱完成验证的时间，NULL 表示未验证',
--     ADD UNIQUE KEY `uk_user_email` (`email`);