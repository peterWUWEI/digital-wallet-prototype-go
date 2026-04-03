-- Run this after the schema is created.
-- Creates a test user + wallet for local API testing.

INSERT INTO `user` (user_id, email, status, created_at, updated_at)
VALUES ('11111111-1111-1111-1111-111111111111', 'test@example.com', 'ACTIVE', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
ON DUPLICATE KEY UPDATE
  email = VALUES(email),
  status = VALUES(status),
  updated_at = CURRENT_TIMESTAMP;

INSERT INTO `wallet` (wallet_id, user_id, balance_cents, status, created_at, updated_at)
VALUES ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', '11111111-1111-1111-1111-111111111111', 100000, 'ACTIVE', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
ON DUPLICATE KEY UPDATE
  balance_cents = VALUES(balance_cents),
  status = VALUES(status),
  updated_at = CURRENT_TIMESTAMP;