package models

import "time"

type Player struct {
	TmpID                   int          `json:"tmpId"`
	Name                    string       `json:"name"`
	AvatarURL               string       `json:"avatarUrl"`
	SmallAvatarURL          string       `json:"smallAvatarUrl"`
	RegisterTime            *time.Time   `json:"registerTime"`
	SteamID                 string       `json:"steamId"`
	GroupName               string       `json:"groupName"`
	GroupColor              string       `json:"groupColor"`
	Mileage                 int64        `json:"mileage"`
	TodayMileage            int64        `json:"todayMileage"`
	LastOnlineTime          *time.Time   `json:"lastOnlineTime"`
	IsJoinVTC               bool         `json:"isJoinVtc"`
	VTCMemberID             int          `json:"vtcMemberId"`
	VTCID                   int          `json:"vtcId"`
	VTCName                 string       `json:"vtcName"`
	VTCRole                 string       `json:"vtcRole"`
	VTCJoinTime             *time.Time   `json:"vtcJoinTime"`
	IsBan                   bool         `json:"isBan"`
	BanUntil                *time.Time   `json:"banUntil"`
	BanCount                int          `json:"banCount"`
	BanReason               string       `json:"banReason"`
	BanReasonZH             string       `json:"banReasonZh"`
	BanHide                 bool         `json:"banHide"`
	IsSponsor               bool         `json:"isSponsor"`
	SponsorAmount           int          `json:"sponsorAmount"`
	SponsorCumulativeAmount int          `json:"sponsorCumulativeAmount"`
	SponsorLevelColor       string       `json:"sponsorLevelColor"`
	SponsorHide             bool         `json:"sponsorHide"`
	VTCHistory              []VTCHistory `json:"vtcHistory"`
	UpdateTime              time.Time    `json:"-"`
}

type PlayerBan struct {
	Expiration *time.Time `json:"expiration"`
	TimeAdded  *time.Time `json:"timeAdded"`
	Reason     string     `json:"reason"`
	Active     bool       `json:"active"`
	AdminName  string     `json:"adminName"`
	AdminID    int        `json:"adminID"`
}

type VTCHistory struct {
	VTCID    int        `json:"vtcId"`
	VTCName  string     `json:"vtcName"`
	JoinDate *time.Time `json:"joinDate"`
	QuitDate *time.Time `json:"quitDate"`
}

type PlayerMileage struct {
	TmpID          int       `json:"tmpId"`
	TmpName        string    `json:"tmpName"`
	ServerID       int       `json:"serverId"`
	AxisX          int       `json:"axisX"`
	AxisY          int       `json:"axisY"`
	Heading        float64   `json:"heading"`
	Distance       int64     `json:"distance"`
	TodayDistance  int64     `json:"todayDistance"`
	LastOnlineTime time.Time `json:"lastOnlineTime"`
}

type MileageRanking struct {
	TmpID    int    `json:"tmpId"`
	TmpName  string `json:"tmpName"`
	Distance int64  `json:"distance"`
	Ranking  int    `json:"ranking"`
}
