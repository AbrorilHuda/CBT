-- 001_init.sql: Skema awal prototipe CAT offline

CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    nis TEXT NOT NULL UNIQUE,
    nama TEXT NOT NULL,
    role TEXT NOT NULL CHECK(role IN ('murid', 'guru', 'proktor', 'admin')),
    password_hash TEXT
);

CREATE TABLE IF NOT EXISTS exams (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    judul TEXT NOT NULL,
    durasi_menit INTEGER NOT NULL,
    mulai INTEGER NOT NULL,
    selesai INTEGER NOT NULL,
    token TEXT NOT NULL,
    settings_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_exams_token ON exams(token);

CREATE TABLE IF NOT EXISTS questions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    tipe TEXT NOT NULL DEFAULT 'pg',
    isi TEXT NOT NULL,
    opsi_json TEXT NOT NULL,
    kunci TEXT NOT NULL,
    poin REAL NOT NULL DEFAULT 1,
    group_id TEXT,
    media TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_questions_exam_id ON questions(exam_id, id);

CREATE TABLE IF NOT EXISTS exam_sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    deadline_at INTEGER NOT NULL,
    urutan_soal_json TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'berjalan' CHECK(status IN ('berjalan', 'selesai')),
    skor REAL,
    UNIQUE(exam_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_exam_sessions_status_deadline ON exam_sessions(status, deadline_at);

CREATE TABLE IF NOT EXISTS answers (
    session_id INTEGER NOT NULL REFERENCES exam_sessions(id) ON DELETE CASCADE,
    question_id INTEGER NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    jawaban TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY(session_id, question_id)
);

CREATE TABLE IF NOT EXISTS auth_sessions (
    token_hash TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    perangkat TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    last_seen INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_user_id ON auth_sessions(user_id);
