CREATE DATABASE IF NOT EXISTS paylens_user;
CREATE DATABASE IF NOT EXISTS paylens_payment;
CREATE DATABASE IF NOT EXISTS paylens_wallet;

CREATE USER IF NOT EXISTS 'paylens'@'%' IDENTIFIED BY 'paylens';
GRANT ALL PRIVILEGES ON paylens_user.* TO 'paylens'@'%';
GRANT ALL PRIVILEGES ON paylens_payment.* TO 'paylens'@'%';
GRANT ALL PRIVILEGES ON paylens_wallet.* TO 'paylens'@'%';

USE paylens_user;

CREATE TABLE users (
  id            CHAR(36)     NOT NULL PRIMARY KEY,
  phone         VARCHAR(20)  NOT NULL,
  name          VARCHAR(100) NOT NULL,
  password_hash VARCHAR(100) NOT NULL,
  status        VARCHAR(16)  NOT NULL DEFAULT 'ACTIVE',
  failed_logins INT          NOT NULL DEFAULT 0,
  created_at    DATETIME(3)  NOT NULL,
  updated_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_phone (phone)
);

USE paylens_payment;

CREATE TABLE apps (
  app_id     VARCHAR(32)  NOT NULL PRIMARY KEY,
  name       VARCHAR(100) NOT NULL,
  key1       VARCHAR(64)  NOT NULL,
  key2       VARCHAR(64)  NOT NULL,
  created_at DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
);

CREATE TABLE orders (
  id              BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
  order_token     CHAR(32)     NOT NULL,
  app_id          VARCHAR(32)  NOT NULL,
  app_trans_id    VARCHAR(40)  NOT NULL,
  app_user        VARCHAR(64)  NOT NULL,
  amount          BIGINT       NOT NULL,
  description     VARCHAR(255) NOT NULL DEFAULT '',
  callback_url    VARCHAR(512) NOT NULL DEFAULT '',
  status          VARCHAR(16)  NOT NULL,
  fail_reason     VARCHAR(64)  NOT NULL DEFAULT '',
  paid_by_user_id VARCHAR(64)  NOT NULL DEFAULT '',
  created_at      DATETIME(3)  NOT NULL,
  updated_at      DATETIME(3)  NOT NULL,
  UNIQUE KEY uk_order_token (order_token),
  UNIQUE KEY uk_app_trans (app_id, app_trans_id)
);

USE paylens_wallet;

CREATE TABLE accounts (
  id         BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  owner_type VARCHAR(16) NOT NULL,
  owner_id   VARCHAR(64) NOT NULL,
  balance    BIGINT      NOT NULL DEFAULT 0,
  currency   CHAR(3)     NOT NULL DEFAULT 'VND',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_owner (owner_type, owner_id)
);

CREATE TABLE transfers (
  id              BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  type            VARCHAR(16) NOT NULL,
  ref             VARCHAR(64) NOT NULL,
  from_account_id BIGINT      NOT NULL,
  to_account_id   BIGINT      NOT NULL,
  amount          BIGINT      NOT NULL,
  created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_type_ref (type, ref)
);

CREATE TABLE ledger_entries (
  id          BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  transfer_id BIGINT      NOT NULL,
  account_id  BIGINT      NOT NULL,
  amount      BIGINT      NOT NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_account (account_id, id),
  KEY idx_transfer (transfer_id)
);
