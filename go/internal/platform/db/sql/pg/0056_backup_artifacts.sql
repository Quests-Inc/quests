-- Two more artifacts in a backup row: the bare git repositories (data/repositories)
-- and the small instance files in data/ (icons, overlay/hooks/stt/telegram/limits json).
ALTER TABLE backuplog ADD COLUMN IF NOT EXISTS repositories_filename TEXT;
ALTER TABLE backuplog ADD COLUMN IF NOT EXISTS repositories_size_bytes INTEGER;
ALTER TABLE backuplog ADD COLUMN IF NOT EXISTS data_files_filename TEXT;
ALTER TABLE backuplog ADD COLUMN IF NOT EXISTS data_files_size_bytes INTEGER;
