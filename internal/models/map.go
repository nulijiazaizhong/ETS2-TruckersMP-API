package models

import "time"

type OnlinePlayer struct {
	TmpID          int       `json:"tmpId"`
	TmpName        string    `json:"tmpName"`
	ServerPlayerID int       `json:"serverPlayerId"`
	ServerID       int       `json:"serverId"`
	AxisX          int       `json:"axisX"`
	AxisY          int       `json:"axisY"`
	Heading        float64   `json:"heading"`
	UpdateTime     time.Time `json:"updateTime"`
}

type PlayerHistoryPoint struct {
	TmpID      int       `json:"tmpId"`
	ServerID   int       `json:"serverId"`
	AxisX      int       `json:"axisX"`
	AxisY      int       `json:"axisY"`
	Heading    float64   `json:"heading"`
	Distance   int       `json:"distance"`
	UpdateTime time.Time `json:"updateTime"`
}

type MapMarker struct {
	ID       int64   `json:"id,string"`
	ParentID int64   `json:"parentId,string"`
	Name     string  `json:"name"`
	MapType  int     `json:"mapType"`
	Type     int     `json:"type"`
	AxisX    float64 `json:"axisX"`
	AxisY    float64 `json:"axisY"`
	IconURL  string  `json:"iconUrl"`
}

type MapPlayerFilter struct {
	ServerID *int
	TmpName  string
	TmpID    *int
	TmpIDs   []int
	AAxisX   *int
	AAxisY   *int
	BAxisX   *int
	BAxisY   *int
}

type MapMarkerFilter struct {
	MapType  int
	Type     *int
	ParentID *int64
	Name     string
	AAxisX   *float64
	AAxisY   *float64
	BAxisX   *float64
	BAxisY   *float64
}
