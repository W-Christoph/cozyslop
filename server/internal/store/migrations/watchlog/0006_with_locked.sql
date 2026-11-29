-- Who someone watches a show with is fixed: only they change it, and nobody
-- is added or taken out by itself. With nobody picked, they watch it alone.
ALTER TABLE watch_list ADD COLUMN with_locked INTEGER NOT NULL DEFAULT 0;
