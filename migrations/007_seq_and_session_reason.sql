-- 007_seq_and_session_reason.sql:
-- 1. answers.seq: nomor urut monoton >= 1 per soal dari klien (mencegah overwrite paket tertukar).
-- 2. auth_sessions.revoked_reason: membedakan 'replaced', 'released', 'logout' untuk 401 spesifik.
-- 3. auth_sessions.exam_id: menyimpan exam_id saat login murid untuk GET /api/me.
-- 4. exams.aturan: teks aturan/instruksi ujian untuk layar instruksi sebelum mulai.

ALTER TABLE answers ADD COLUMN seq INTEGER NOT NULL DEFAULT 1;

ALTER TABLE auth_sessions ADD COLUMN revoked_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_sessions ADD COLUMN exam_id INTEGER NOT NULL DEFAULT 0;

ALTER TABLE exams ADD COLUMN aturan TEXT NOT NULL DEFAULT '';
