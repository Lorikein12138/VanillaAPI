CREATE TABLE IF NOT EXISTS group_display_platform_icons (
    platform_key TEXT COLLATE "C" PRIMARY KEY CHECK (platform_key LIKE 'custom:_%'),
    data_url TEXT NOT NULL CHECK (octet_length(data_url) BETWEEN 1 AND 87407)
);
