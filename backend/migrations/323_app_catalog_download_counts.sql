-- Count successful installer redirects across all versions and platforms.
CREATE TABLE IF NOT EXISTS app_catalog_download_counts (
    app_id bigint PRIMARY KEY,
    download_count bigint NOT NULL DEFAULT 0
);
