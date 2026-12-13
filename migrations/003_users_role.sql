-- 003_users_role.sql: perbaikan B1 (docs/STATUS.md).
-- Migrasi 001 pernah diedit di tempat untuk menambah role 'proktor' sehingga DB lama tidak ikut berubah.
-- SQLite tidak bisa mengubah CHECK, jadi tabel users dibangun ulang (prosedur resmi 12 langkah;
-- runner migrasi menonaktifkan foreign_keys selama migrasi dan menjalankan foreign_key_check sebelum commit).

CREATE TABLE users_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    nis TEXT NOT NULL UNIQUE,
    nama TEXT NOT NULL,
    role TEXT NOT NULL CHECK(role IN ('murid', 'guru', 'proktor', 'admin')),
    password_hash TEXT,
    pin_hmac TEXT
);

INSERT INTO users_new (id, nis, nama, role, password_hash, pin_hmac)
SELECT id, nis, nama, role, password_hash, pin_hmac FROM users;

DROP TABLE users;
ALTER TABLE users_new RENAME TO users;
