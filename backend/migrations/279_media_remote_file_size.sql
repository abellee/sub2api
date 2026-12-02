-- Remote files may have no Content-Length. Zero means unknown, never a fabricated size.
ALTER TABLE media_generation_files
    DROP CONSTRAINT IF EXISTS media_generation_files_size_bytes_check;
ALTER TABLE media_generation_files
    ADD CONSTRAINT media_generation_files_size_bytes_check CHECK (size_bytes >= 0);
