-- Anti-cheat violation tracking and proctor-unlockable session lock.
ALTER TABLE exam_sessions ADD COLUMN violation_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE exam_sessions ADD COLUMN locked_reason TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS session_violations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id INTEGER NOT NULL REFERENCES exam_sessions(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    duration_sec INTEGER NOT NULL DEFAULT 0,
    detail TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_session_violations_session ON session_violations(session_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_session_violations_exam ON session_violations(exam_id, created_at DESC);
