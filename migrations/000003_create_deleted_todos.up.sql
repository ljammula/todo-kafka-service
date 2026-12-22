-- Remembers every consumed delete so a create consumed later (the topics are
-- unordered) or replayed cannot bring the todo back. Rows are kept forever.
CREATE TABLE IF NOT EXISTS deleted_todos (
    id TEXT PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
