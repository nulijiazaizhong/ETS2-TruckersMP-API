package truckersmp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type Timestamp struct{ time.Time }

func (t *Timestamp) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			t.Time = parsed
			return nil
		}
	}
	return fmt.Errorf("unsupported TruckersMP timestamp %q", value)
}

type FlexibleBool bool

func (b *FlexibleBool) UnmarshalJSON(data []byte) error {
	var value bool
	if err := json.Unmarshal(data, &value); err == nil {
		*b = FlexibleBool(value)
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	parsed, err := strconv.ParseBool(text)
	if err != nil {
		return err
	}
	*b = FlexibleBool(parsed)
	return nil
}

type envelope[T any] struct {
	Error      FlexibleBool `json:"error"`
	Response   T            `json:"response"`
	Descriptor string       `json:"descriptor"`
}

type UpstreamError struct{ Descriptor string }

func (e *UpstreamError) Error() string { return "TruckersMP: " + e.Descriptor }

type Player struct {
	ID          int        `json:"id"`
	Name        string     `json:"name"`
	Avatar      string     `json:"avatar"`
	SmallAvatar string     `json:"smallAvatar"`
	JoinDate    *Timestamp `json:"joinDate"`
	SteamID     string     `json:"steamID"`
	Banned      bool       `json:"banned"`
	BannedUntil *Timestamp `json:"bannedUntil"`
	BansCount   int        `json:"bansCount"`
	DisplayBans bool       `json:"displayBans"`
	GroupName   string     `json:"groupName"`
	GroupColor  string     `json:"groupColor"`
	VTC         struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		Tag      string `json:"tag"`
		InVTC    bool   `json:"inVTC"`
		MemberID int    `json:"memberID"`
	} `json:"vtc"`
	VTCHistory []struct {
		ID       int        `json:"id"`
		Name     string     `json:"name"`
		JoinDate *Timestamp `json:"joinDate"`
		LeftDate *Timestamp `json:"leftDate"`
	} `json:"vtcHistory"`
	Patreon struct {
		Active         bool   `json:"active"`
		Color          string `json:"color"`
		CurrentPledge  int    `json:"currentPledge"`
		LifetimePledge int    `json:"lifetimePledge"`
		Hidden         bool   `json:"hidden"`
	} `json:"patreon"`
}

type Ban struct {
	Expiration *Timestamp `json:"expiration"`
	TimeAdded  *Timestamp `json:"timeAdded"`
	Reason     string     `json:"reason"`
	Active     bool       `json:"active"`
	AdminName  string     `json:"adminName"`
	AdminID    int        `json:"adminID"`
}

type Server struct {
	ID                   int    `json:"id"`
	Game                 string `json:"game"`
	IP                   string `json:"ip"`
	Port                 int    `json:"port"`
	Name                 string `json:"name"`
	ShortName            string `json:"shortname"`
	Online               bool   `json:"online"`
	MapID                int    `json:"mapid"`
	Players              int    `json:"players"`
	Queue                int    `json:"queue"`
	MaxPlayers           int    `json:"maxplayers"`
	SpeedLimiter         int    `json:"speedlimiter"`
	Collisions           bool   `json:"collisions"`
	PoliceCarsForPlayers bool   `json:"policecarsforplayers"`
	AFKEnabled           bool   `json:"afkenabled"`
}

type VTC struct {
	ID           int        `json:"id"`
	Name         string     `json:"name"`
	OwnerID      int        `json:"owner_id"`
	Logo         string     `json:"logo"`
	Cover        string     `json:"cover"`
	MembersCount int        `json:"members_count"`
	Verified     bool       `json:"verified"`
	Validated    bool       `json:"validated"`
	Created      *Timestamp `json:"created"`
}

type VTCMember struct {
	MemberID int        `json:"id"`
	UserID   int        `json:"user_id"`
	Username string     `json:"username"`
	Role     string     `json:"role"`
	IsOwner  bool       `json:"is_owner"`
	JoinDate *Timestamp `json:"joinDate"`
}

type VTCMembers struct {
	Members      []VTCMember `json:"members"`
	MembersCount int         `json:"members_count"`
}

type Version struct {
	Name                    string `json:"name"`
	SupportedGameVersion    string `json:"supported_game_version"`
	SupportedATSGameVersion string `json:"supported_ats_game_version"`
}

type GameTime struct {
	Error      FlexibleBool `json:"error"`
	GameTime   int64        `json:"game_time"`
	Descriptor string       `json:"descriptor"`
}
