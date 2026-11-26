CREATE TABLE IF NOT EXISTS api_logs (
  id bigint NOT NULL, request_time timestamptz NOT NULL, request_method varchar(10) NOT NULL,
  full_url varchar(512) NOT NULL, url varchar(512) NOT NULL, client_ip varchar(64) NOT NULL,
  param varchar(5000), response_time int NOT NULL DEFAULT 0, status int NOT NULL DEFAULT 0,
  error_msg varchar(1000), request_id varchar(64), PRIMARY KEY (request_time,id)
);
CREATE INDEX IF NOT EXISTS idx_api_logs_url ON api_logs(url);

CREATE UNLOGGED TABLE IF NOT EXISTS game_online_player (
  tmp_id int, tmp_name varchar(100), server_player_id int, server_id int,
  axis_x int, axis_y int, heading double precision, update_time timestamptz
);
CREATE INDEX IF NOT EXISTS idx_game_online_player_axis ON game_online_player(axis_x,axis_y);
CREATE INDEX IF NOT EXISTS idx_game_online_player_tmp_id ON game_online_player(tmp_id);

CREATE SEQUENCE IF NOT EXISTS game_online_player_history_id_seq;
CREATE TABLE IF NOT EXISTS game_online_player_history (
  id bigint NOT NULL DEFAULT nextval('game_online_player_history_id_seq'), tmp_id int, server_id int,
  axis_x int, axis_y int, heading double precision, distance int, update_time timestamptz NOT NULL,
  PRIMARY KEY(id,update_time)
);
CREATE INDEX IF NOT EXISTS idx_game_online_player_history_lookup ON game_online_player_history(tmp_id,server_id,update_time);

CREATE TABLE IF NOT EXISTS game_player (
  tmp_id int PRIMARY KEY, name varchar(100), avatar_url varchar(255), small_avatar_url varchar(255),
  register_time timestamptz, steam_id varchar(30), group_name varchar(50), group_color varchar(6),
  is_join_vtc boolean, vtc_member_id int, vtc_id int, vtc_name varchar(100), vtc_role varchar(100),
  vtc_join_time timestamptz, is_ban boolean DEFAULT false, ban_until timestamptz, ban_count int DEFAULT 0,
  ban_reason text, ban_reason_zh text, ban_hide boolean DEFAULT false, is_sponsor boolean DEFAULT false,
  sponsor_amount int, sponsor_cumulative_amount int, sponsor_level_color varchar(6), sponsor_hide boolean,
  update_time timestamptz NOT NULL
);

CREATE SEQUENCE IF NOT EXISTS game_player_mileage_id_seq;
CREATE TABLE IF NOT EXISTS game_player_mileage (
  id bigint NOT NULL DEFAULT nextval('game_player_mileage_id_seq'), tmp_id int NOT NULL UNIQUE,
  tmp_name varchar(100) NOT NULL, server_id int, axis_x int, axis_y int, heading double precision,
  distance bigint NOT NULL DEFAULT 0, today_distance bigint NOT NULL DEFAULT 0, update_time timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_game_player_mileage_distance ON game_player_mileage(distance DESC);
CREATE INDEX IF NOT EXISTS idx_game_player_mileage_today ON game_player_mileage(today_distance DESC);

CREATE TABLE IF NOT EXISTS game_player_vtc_history (
  tmp_id int NOT NULL, vtc_id int NOT NULL, vtc_name varchar(100), join_date date, quit_date date
);
CREATE INDEX IF NOT EXISTS idx_game_player_vtc_history_base ON game_player_vtc_history(tmp_id,vtc_id);

CREATE UNLOGGED TABLE IF NOT EXISTS game_server (
  server_id int PRIMARY KEY, server_ip varchar(64), server_port int, server_name varchar(100), short_name varchar(50),
  is_online boolean, player_count int NOT NULL DEFAULT 0, queue_count int NOT NULL DEFAULT 0,
  max_player int NOT NULL DEFAULT 0, speed_limiter_enable boolean NOT NULL DEFAULT false,
  collisions_enable boolean NOT NULL DEFAULT false, police_car_enable boolean NOT NULL DEFAULT false,
  afk_enable boolean NOT NULL DEFAULT false, update_time timestamptz
);

CREATE SEQUENCE IF NOT EXISTS game_server_history_id_seq;
CREATE TABLE IF NOT EXISTS game_server_history (
  id bigint NOT NULL DEFAULT nextval('game_server_history_id_seq'), server_id int NOT NULL,
  player_count int NOT NULL DEFAULT 0, update_time timestamptz, PRIMARY KEY(id)
);
CREATE INDEX IF NOT EXISTS idx_game_server_history_server ON game_server_history(server_id,update_time);

CREATE SEQUENCE IF NOT EXISTS game_steam_dlc_id_seq;
CREATE TABLE IF NOT EXISTS game_steam_dlc (
  id bigint NOT NULL DEFAULT nextval('game_steam_dlc_id_seq'), app_id int NOT NULL UNIQUE,
  name varchar(255) NOT NULL, type smallint, description text, header_image_url varchar(512),
  background_image_url varchar(512), original_price int NOT NULL DEFAULT 0, final_price int NOT NULL DEFAULT 0,
  discount int NOT NULL DEFAULT 0, internal_id varchar(50), update_time timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS game_tmp_version (
  tmp_version varchar(50) NOT NULL, support_game_version varchar(50) NOT NULL,
  support_ats_game_version varchar(50) NOT NULL DEFAULT '', official_game_version varchar(50) NOT NULL,
  official_ats_game_version varchar(50) NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS game_vtc (
  vtc_id int PRIMARY KEY, name varchar(100) NOT NULL, level smallint NOT NULL DEFAULT 1,
  owner_tmp_id int, logo_url varchar(255), cover_url varchar(255), member_count int NOT NULL DEFAULT 0,
  create_time timestamptz NOT NULL, update_time timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS map_marker (
  id bigint PRIMARY KEY, parent_id bigint NOT NULL DEFAULT 0, name varchar(100), map_type smallint NOT NULL,
  type smallint NOT NULL, axis_x decimal(10,2) NOT NULL, axis_y decimal(10,2) NOT NULL, icon_url varchar(255)
);
CREATE INDEX IF NOT EXISTS idx_map_marker_type ON map_marker(type);
CREATE INDEX IF NOT EXISTS idx_map_marker_axis ON map_marker(axis_x,axis_y);
CREATE INDEX IF NOT EXISTS idx_map_marker_map_type ON map_marker(map_type);

CREATE SEQUENCE IF NOT EXISTS sys_config_id_seq;
CREATE TABLE IF NOT EXISTS sys_config (
  id bigint NOT NULL DEFAULT nextval('sys_config_id_seq'), config_key varchar(100) NOT NULL UNIQUE,
  config_value text, description varchar(255), update_time timestamptz
);

ALTER TABLE game_online_player_history ALTER COLUMN id SET DEFAULT nextval('game_online_player_history_id_seq');
ALTER TABLE game_player_mileage ALTER COLUMN id SET DEFAULT nextval('game_player_mileage_id_seq');
ALTER TABLE game_server_history ALTER COLUMN id SET DEFAULT nextval('game_server_history_id_seq');
ALTER TABLE game_steam_dlc ALTER COLUMN id SET DEFAULT nextval('game_steam_dlc_id_seq');
ALTER TABLE sys_config ALTER COLUMN id SET DEFAULT nextval('sys_config_id_seq');
