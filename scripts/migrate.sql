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

CREATE TABLE IF NOT EXISTS `user` (
    `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
    `username` varchar(50) NOT NULL COMMENT '用户名',
    `password_hash` varchar(255) NOT NULL COMMENT '密码哈希',
    `created_at` datetime(3) DEFAULT NULL COMMENT '创建时间',
    PRIMARY KEY (`id`),
    UNIQUE KEY `idx_users_username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='用户表';