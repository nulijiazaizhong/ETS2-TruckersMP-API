package models

import "time"

type DLC struct {
	AppID              int       `json:"appId"`
	Name               string    `json:"name"`
	Type               int       `json:"type"`
	Description        string    `json:"description"`
	HeaderImageURL     string    `json:"headerImageUrl"`
	BackgroundImageURL string    `json:"backgroundImageUrl"`
	OriginalPrice      int       `json:"originalPrice"`
	FinalPrice         int       `json:"finalPrice"`
	Discount           int       `json:"discount"`
	UpdateTime         time.Time `json:"-"`
}

type TMPVersion struct {
	TMPVersion              string `json:"tmpVersion"`
	SupportETS2GameVersion  string `json:"supportETS2GameVersion"`
	SupportATSGameVersion   string `json:"supportATSGameVersion"`
	OfficialGameETS2Version string `json:"officialGameETS2Version"`
	OfficialATSGameVersion  string `json:"officialATSGameVersion"`
}
