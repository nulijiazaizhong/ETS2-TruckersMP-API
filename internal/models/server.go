package models

import "time"

type Server struct {
	ServerID           int             `json:"serverId"`
	ServerIP           string          `json:"serverIp"`
	ServerPort         int             `json:"serverPort"`
	ServerName         string          `json:"serverName"`
	ShortName          string          `json:"shortName"`
	IsOnline           bool            `json:"isOnline"`
	PlayerCount        int             `json:"playerCount"`
	QueueCount         int             `json:"queueCount"`
	MaxPlayer          int             `json:"maxPlayer"`
	SpeedLimiterEnable bool            `json:"speedLimiterEnable"`
	CollisionsEnable   bool            `json:"collisionsEnable"`
	PoliceCarEnable    bool            `json:"policeCarEnable"`
	AFKEnable          bool            `json:"afkEnable"`
	UpdateTime         time.Time       `json:"updateTime"`
	PlayerHistory      []PlayerHistory `json:"playerHistory"`
}

type PlayerHistory struct {
	PlayerCount int       `json:"playerCount"`
	UpdateTime  time.Time `json:"updateTime"`
}

type ServerTime struct {
	GameTime time.Time `json:"gameTime"`
}
