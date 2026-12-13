-- 006_drop_evolving_checks.sql: hapus CHECK kaku untuk kolom yang nilainya dapat berkembang
-- (users.role, exam_sessions.status, answers.koreksi_status). Validasi dipindahkan ke kode Go.
-- questions.tipe sudah tidak memakai CHECK sejak 001.

CREATE TABLE users_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    nis TEXT NOT NULL UNIQUE,
    nama TEXT NOT NULL,
    role TEXT NOT NULL,
    password_hash TEXT,
    pin_hmac TEXT
);

INSERT INTO users_v2 (id, nis, nama, role, password_hash, pin_hmac)
SELECT id, nis, nama, role, password_hash, pin_hmac FROM users;

DROP TABLE users;
ALTER TABLE users_v2 RENAME TO users;

CREATE TABLE exam_sessions_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    started_at INTEGER,
    deadline_at INTEGER,
    urutan_soal_json TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'menunggu_siap',
    skor REAL,
    UNIQUE(exam_id, user_id)
);

INSERT INTO exam_sessions_v2 (id, exam_id, user_id, created_at, started_at, deadline_at, urutan_soal_json, status, skor)
SELECT id, exam_id, user_id, created_at, started_at, deadline_at, urutan_soal_json, status, skor FROM exam_sessions;

DROP TABLE exam_sessions;
ALTER TABLE exam_sessions_v2 RENAME TO exam_sessions;

CREATE INDEX idx_exam_sessions_status_deadline ON exam_sessions(status, deadline_at);
CREATE INDEX idx_exam_sessions_status_created ON exam_sessions(status, created_at);

CREATE TABLE answers_v2 (
    session_id INTEGER NOT NULL REFERENCES exam_sessions(id) ON DELETE CASCADE,
    question_id INTEGER NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    jawaban TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    nilai_manual REAL,
    catatan_koreksi TEXT NOT NULL DEFAULT '',
    koreksi_status TEXT NOT NULL DEFAULT 'otomatis',
    PRIMARY KEY(session_id, question_id)
);

INSERT INTO answers_v2 (session_id, question_id, jawaban, updated_at, nilai_manual, catatan_koreksi, koreksi_status)
SELECT session_id, question_id, jawaban, updated_at, nilai_manual, catatan_koreksi, koreksi_status FROM answers;

DROP TABLE answers;
ALTER TABLE answers_v2 RENAME TO answers;
