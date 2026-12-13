-- 005_question_types.sql: dukungan tipe soal campuran (pilihan_ganda, esai, dan kesiapan tipe mendatang)
-- serta kolom nilai manual per jawaban untuk koreksi guru.

UPDATE questions SET tipe = 'pilihan_ganda' WHERE tipe = 'pg';

ALTER TABLE questions ADD COLUMN metadata_json TEXT NOT NULL DEFAULT '{}';

ALTER TABLE answers ADD COLUMN nilai_manual REAL;
ALTER TABLE answers ADD COLUMN catatan_koreksi TEXT NOT NULL DEFAULT '';
ALTER TABLE answers ADD COLUMN koreksi_status TEXT NOT NULL DEFAULT 'otomatis'
    CHECK(koreksi_status IN ('otomatis', 'menunggu', 'selesai'));
