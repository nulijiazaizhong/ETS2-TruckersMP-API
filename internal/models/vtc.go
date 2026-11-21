package models

import "time"

type VTC struct {
	VTCID       int       `json:"vtcId"`
	Name        string    `json:"name"`
	Level       int       `json:"level"`
	OwnerTmpID  int       `json:"ownerTmpId"`
	LogoURL     string    `json:"logoUrl"`
	CoverURL    string    `json:"coverUrl"`
	MemberCount int       `json:"memberCount"`
	CreateTime  time.Time `json:"createTime"`
	UpdateTime  time.Time `json:"-"`
}

type VTCMember struct {
	TmpID    int        `json:"tmpId"`
	MemberID int        `json:"memberId"`
	Name     string     `json:"name"`
	Role     string     `json:"role"`
	IsOwner  bool       `json:"isOwner"`
	JoinDate *time.Time `json:"joinDate"`
}
