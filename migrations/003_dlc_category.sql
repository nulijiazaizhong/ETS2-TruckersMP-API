CREATE TABLE IF NOT EXISTS game_dlc_category (
  app_id int PRIMARY KEY,
  type smallint NOT NULL CHECK (type BETWEEN 1 AND 6),
  note varchar(255),
  update_time timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE game_dlc_category IS '开发者维护的 DLC 人工分类；1地图 2货物 3挂车 4改装内饰 5涂装 6免费';
COMMENT ON COLUMN game_dlc_category.app_id IS 'Steam DLC AppID，对应 game_steam_dlc.app_id';
COMMENT ON COLUMN game_dlc_category.type IS '人工分类，查询和同步时优先于 game_steam_dlc.type';

INSERT INTO game_dlc_category (app_id,type,note) VALUES
  (227310,1,'Going East!'),
  (304212,1,'Scandinavia'),
  (531130,1,'Vive la France !'),
  (558244,1,'Italia'),
  (925580,1,'Beyond the Baltic Sea'),
  (1056760,1,'Road to the Black Sea'),
  (1209460,1,'Iberia'),
  (1536500,1,'Heart of Russia'),
  (2004210,1,'West Balkans'),
  (2604420,1,'Greece'),
  (2780810,1,'Nordic Horizons'),
  (304214,2,'High Power Cargo Pack'),
  (531131,2,'Heavy Cargo Pack'),
  (558245,2,'Special Transport'),
  (4348650,2,'Bobcat Cargo Pack'),
  (388477,3,'Schwarzmüller Trailer Pack'),
  (933610,3,'Krone Trailer Pack'),
  (2193220,3,'Feldbinder Trailer Pack'),
  (2455690,3,'Wielton Trailer Pack'),
  (2569750,3,'TIRSAN Trailer Pack'),
  (2833100,3,'Schmitz Cargobull Trailer Pack'),
  (3034940,3,'Kögel Trailer Pack'),
  (3034950,3,'Kässbohrer Trailer Pack')
ON CONFLICT (app_id) DO NOTHING;

INSERT INTO game_dlc_category (app_id,type,note)
SELECT app_id,5,'按名称初始化的涂装分类'
FROM game_steam_dlc
WHERE name ILIKE '%Paint Jobs Pack%'
ON CONFLICT (app_id) DO NOTHING;
