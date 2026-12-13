-- 004_session_ready.sql: timer ujian baru berjalan setelah klien menyatakan paket siap (POST /api/sessions/{id}/ready).
-- - started_at / deadline_at boleh NULL (NULL selama status 'menunggu_siap').
-- - created_at baru: dipakai membatalkan sesi 'menunggu_siap' yang terlalu lama.
-- - status memuat juga 'menunggu_koreksi' (dipakai saat ada soal esai; lihat Tahap 2) supaya tabel tidak perlu dibangun ulang lagi.
-- Sesi lama yang sudah berjalan/selesai disalin apa adanya.

CREATE TABLE exam_sessions_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    started_at INTEGER,
    deadline_at INTEGER,
    urutan_soal_json TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'menunggu_siap'
        CHECK(status IN ('menunggu_siap', 'berjalan', 'selesai', 'menunggu_koreksi')),
    skor REAL,
    UNIQUE(exam_id, user_id)
);

INSERT INTO exam_sessions_new (id, exam_id, user_id, created_at, started_at, deadline_at, urutan_soal_json, status, skor)
SELECT id, exam_id, user_id, started_at, started_at, deadline_at, urutan_soal_json, status, skor FROM exam_sessions;

DROP TABLE exam_sessions;
ALTER TABLE exam_sessions_new RENAME TO exam_sessions;

CREATE INDEX idx_exam_sessions_status_deadline ON exam_sessions(status, deadline_at);
CREATE INDEX idx_exam_sessions_status_created ON exam_sessions(status, created_at);
