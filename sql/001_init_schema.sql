-- Initializes the local MySQL schema for the digital wallet prototype.
-- This file is executed automatically by the MySQL Docker image on first startup
-- when mounted/copied into /docker-entrypoint-initdb.d/.

SET NAMES utf8mb4;
SET time_zone = '+00:00';

-- Create tables in dependency order

CREATE TABLE IF NOT EXISTS `user` (
  `user_id` CHAR(36) NOT NULL,
  `email` VARCHAR(255) NOT NULL,
  `status` ENUM('ACTIVE', 'SUSPENDED', 'DELETED') NOT NULL DEFAULT 'ACTIVE',
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`user_id`),
  UNIQUE KEY `uk_user_email` (`email`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `wallet` (
  `wallet_id` CHAR(36) NOT NULL,
  `user_id` CHAR(36) NOT NULL,
  `balance_cents` BIGINT NOT NULL DEFAULT 0,
  `status` ENUM('ACTIVE', 'FROZEN', 'CLOSED') NOT NULL DEFAULT 'ACTIVE',
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`wallet_id`),
  UNIQUE KEY `uk_wallet_user_id` (`user_id`),
  CONSTRAINT `fk_wallet_user`
    FOREIGN KEY (`user_id`) REFERENCES `user` (`user_id`)
    ON DELETE RESTRICT ON UPDATE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `transaction` (
  `transaction_id` CHAR(36) NOT NULL,
  `wallet_id` CHAR(36) NOT NULL,
  `type` ENUM('DEPOSIT', 'WITHDRAWAL', 'TRANSFER') NOT NULL,
  `amount_cents` BIGINT NOT NULL,
  `status` ENUM('PENDING', 'COMPLETED', 'FAILED', 'REVERSED') NOT NULL DEFAULT 'PENDING',
  `idempotency_key` VARCHAR(128) NOT NULL,
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`transaction_id`),
  UNIQUE KEY `uk_transaction_idempotency_key` (`idempotency_key`),
  KEY `idx_transaction_wallet_id_created_at` (`wallet_id`, `created_at`),
  CONSTRAINT `fk_transaction_wallet`
    FOREIGN KEY (`wallet_id`) REFERENCES `wallet` (`wallet_id`)
    ON DELETE RESTRICT ON UPDATE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `audit_log` (
  `audit_id` CHAR(36) NOT NULL,
  `entity_type` VARCHAR(64) NOT NULL,
  `entity_id` CHAR(36) NOT NULL,
  `action` VARCHAR(128) NOT NULL,
  `actor` VARCHAR(128) NOT NULL,
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `metadata` JSON NULL,
  PRIMARY KEY (`audit_id`),
  KEY `idx_audit_entity` (`entity_type`, `entity_id`),
  KEY `idx_audit_created_at` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

