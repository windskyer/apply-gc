CREATE TABLE IF NOT EXISTS products (
 id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 name VARCHAR(255) NOT NULL,
 face_usd INT NOT NULL,
 price_cents BIGINT NOT NULL CHECK (price_cents > 0),
 active BOOLEAN NOT NULL DEFAULT TRUE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS orders (
 id VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 email VARCHAR(254) COLLATE utf8mb4_bin NOT NULL,
 token_hash CHAR(64) CHARACTER SET ascii NOT NULL,
 product_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 quantity INT NOT NULL CHECK (quantity BETWEEN 1 AND 5),
 amount_cents BIGINT NOT NULL,
 payment_status VARCHAR(20) NOT NULL DEFAULT 'pending',
 delivery_status VARCHAR(20) NOT NULL DEFAULT 'pending',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 expires_at DATETIME(6) NOT NULL,
 reviewed_by BIGINT,
 FOREIGN KEY (product_id) REFERENCES products(id),
 INDEX order_expiry(payment_status,expires_at),
 INDEX order_email(email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS gift_cards (
 id BIGINT PRIMARY KEY AUTO_INCREMENT,
 product_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 ciphertext TEXT NOT NULL,
 fingerprint CHAR(64) CHARACTER SET ascii NOT NULL UNIQUE,
 order_id VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin,
 reserved_until DATETIME(6),
 FOREIGN KEY (product_id) REFERENCES products(id),
 FOREIGN KEY (order_id) REFERENCES orders(id),
 INDEX cards_available(product_id,order_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS jobs (
 id BIGINT PRIMARY KEY AUTO_INCREMENT,
 order_id VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 kind VARCHAR(20) NOT NULL,
 done BOOLEAN NOT NULL DEFAULT FALSE,
 attempts INT NOT NULL DEFAULT 0,
 next_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY (order_id) REFERENCES orders(id),
 UNIQUE KEY job_kind(order_id,kind)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS audit_logs (
 id BIGINT PRIMARY KEY AUTO_INCREMENT,
 order_id VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin,
 action VARCHAR(40) NOT NULL,
 actor BIGINT,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS email_codes (
 email VARCHAR(254) COLLATE utf8mb4_bin PRIMARY KEY,
 code_hash CHAR(64) CHARACTER SET ascii NOT NULL,
 attempts INT NOT NULL DEFAULT 0,
 expires_at DATETIME(6) NOT NULL,
 sent_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS payment_qr_images (
 path VARCHAR(100) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 content MEDIUMBLOB NOT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS restock_requests (
 id BIGINT PRIMARY KEY AUTO_INCREMENT,
 product_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 product_name VARCHAR(255) NOT NULL,
 face_usd INT NOT NULL,
 price_cents BIGINT NOT NULL,
 email VARCHAR(254) NOT NULL,
 quantity INT NOT NULL,
 created_at DATETIME(6) NOT NULL,
 next_at DATETIME(6) NULL,
 FOREIGN KEY (product_id) REFERENCES products(id),
 INDEX restock_duplicate(product_id,email,created_at),
 INDEX restock_queue(next_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS restock_mail_queue (
 request_id BIGINT PRIMARY KEY,
 next_at DATETIME(6) NOT NULL,
 attempts INT NOT NULL DEFAULT 0,
 FOREIGN KEY (request_id) REFERENCES restock_requests(id),
 INDEX restock_mail_due(next_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS restock_progress (
 request_id BIGINT PRIMARY KEY,
 revision INT NOT NULL,
 stage VARCHAR(16) NOT NULL,
 eta VARCHAR(16) NOT NULL,
 note VARCHAR(300) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 next_at DATETIME(6) NULL,
 attempts INT NOT NULL DEFAULT 0,
 sent_at DATETIME(6) NULL,
 FOREIGN KEY (request_id) REFERENCES restock_requests(id),
 INDEX progress_due(next_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS refunds (
 order_id VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 amount_cents BIGINT NOT NULL,
 reason VARCHAR(300) NOT NULL,
 decision VARCHAR(300) NOT NULL DEFAULT '',
 reference VARCHAR(64) CHARACTER SET ascii UNIQUE,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 reviewed_at DATETIME(6),
 refunded_at DATETIME(6),
 FOREIGN KEY (order_id) REFERENCES orders(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS telegram_messages (
 chat_id VARCHAR(64) CHARACTER SET ascii NOT NULL,
 message_id BIGINT NOT NULL,
 order_id VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 photo BOOLEAN NOT NULL,
 is_refund BOOLEAN NOT NULL,
 revision BIGINT NOT NULL DEFAULT 0,
 next_at DATETIME(6) NULL,
 PRIMARY KEY(chat_id,message_id),
 INDEX pending_edits(chat_id,next_at),
 FOREIGN KEY(order_id) REFERENCES orders(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS support_messages (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  session_hash CHAR(64) CHARACTER SET ascii NOT NULL,
  chat_id BIGINT NOT NULL,
  message_id BIGINT NOT NULL,
  staff BOOLEAN NOT NULL,
  body TEXT NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  UNIQUE KEY telegram_source (chat_id,message_id),
  KEY conversation (session_hash,id),
  KEY expiry (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
