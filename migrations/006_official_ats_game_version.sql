ALTER TABLE game_tmp_version
  ADD COLUMN IF NOT EXISTS official_ats_game_version varchar(50) NOT NULL DEFAULT '';
