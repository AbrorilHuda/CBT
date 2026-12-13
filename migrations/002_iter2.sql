-- 002_iter2.sql: PIN murid (HMAC), device_id sesi aktif, token_active pintu proktor, app_settings, dan gladi_reports

CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

ALTER TABLE users ADD COLUMN pin_hmac TEXT;

ALTER TABLE exams ADD COLUMN token_active INTEGER NOT NULL DEFAULT 1;

ALTER TABLE auth_sessions ADD COLUMN device_id TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS gladi_reports (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',
    download_ms REAL NOT NULL,
    download_bytes INTEGER NOT NULL,
    save_p50_ms REAL NOT NULL,
    save_p95_ms REAL NOT NULL,
    retries INTEGER NOT NULL DEFAULT 0,
    failures INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_gladi_reports_created_at ON gladi_reports(created_at);
