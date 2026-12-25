-- Null: no due date, or a todo stored before due dates were.
ALTER TABLE todos ADD COLUMN IF NOT EXISTS due_date DATE;
