-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_tv_shows" table
CREATE TABLE `new_tv_shows` (`id` integer NOT NULL PRIMARY KEY AUTOINCREMENT, `create_time` datetime NOT NULL, `update_time` datetime NOT NULL, `title` text NOT NULL, `original_title` text NULL, `year` integer NOT NULL, `first_aired` datetime NULL, `overview` text NULL, `series_status` text NOT NULL DEFAULT ('continuing'), `type` text NOT NULL DEFAULT ('standard'), `monitored` bool NOT NULL DEFAULT (true), `tvdb_id` integer NULL, `tmdb_tv_id` integer NULL, `imdb_id` text NULL, `poster_path` text NULL, `network` text NULL, `certification` text NULL, `creator` text NULL, `runtime` integer NULL DEFAULT (0), `rating` real NULL DEFAULT (0), `genres` json NULL, `aliases` json NULL, `last_refreshed_at` datetime NULL, `quality_profile` text NULL);
-- copy rows from old table "tv_shows" to new temporary table "new_tv_shows"
INSERT INTO `new_tv_shows` (`id`, `create_time`, `update_time`, `title`, `original_title`, `year`, `first_aired`, `overview`, `series_status`, `type`, `monitored`, `tvdb_id`, `imdb_id`, `poster_path`, `network`, `certification`, `creator`, `runtime`, `rating`, `genres`, `aliases`, `last_refreshed_at`, `quality_profile`) SELECT `id`, `create_time`, `update_time`, `title`, `original_title`, `year`, `first_aired`, `overview`, `series_status`, `type`, `monitored`, `tvdb_id`, `imdb_id`, `poster_path`, `network`, `certification`, `creator`, `runtime`, `rating`, `genres`, `aliases`, `last_refreshed_at`, `quality_profile` FROM `tv_shows`;
-- drop "tv_shows" table after copying rows
DROP TABLE `tv_shows`;
-- rename temporary table "new_tv_shows" to "tv_shows"
ALTER TABLE `new_tv_shows` RENAME TO `tv_shows`;
-- create index "tv_shows_tvdb_id_key" to table: "tv_shows"
CREATE UNIQUE INDEX `tv_shows_tvdb_id_key` ON `tv_shows` (`tvdb_id`);
-- create index "tv_shows_tmdb_tv_id_key" to table: "tv_shows"
CREATE UNIQUE INDEX `tv_shows_tmdb_tv_id_key` ON `tv_shows` (`tmdb_tv_id`);
-- create index "tvshow_create_time" to table: "tv_shows"
CREATE INDEX `tvshow_create_time` ON `tv_shows` (`create_time`);
-- create index "tvshow_series_status" to table: "tv_shows"
CREATE INDEX `tvshow_series_status` ON `tv_shows` (`series_status`);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
