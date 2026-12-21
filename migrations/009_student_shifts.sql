-- 009_student_shifts.sql: Tambah kolom kelas dan sesi (gelombang) fleksibel untuk peserta ujian.
ALTER TABLE users ADD COLUMN kelas TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN sesi INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_users_role_sesi ON users(role, sesi);
