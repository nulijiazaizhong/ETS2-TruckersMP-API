package models

import "time"

type VTCCollection struct {
	Recent        []VTC `json:"recent"`
	Featured      []VTC `json:"featured"`
	FeaturedCover []VTC `json:"featuredCover"`
}

type VTCQuery struct {
	News, Roles, Members, Events, Attending, Partners bool
	NewsID, RoleID, MemberID, EventID                 int
}

type VTCDetails struct {
	*VTC
	News      []VTCNews   `json:"news,omitzero"`
	Roles     []VTCRole   `json:"roles,omitzero"`
	Members   []VTCMember `json:"members,omitzero"`
	Events    []Event     `json:"events,omitzero"`
	Attending []Event     `json:"attending,omitzero"`
	*VTCPartners
	Article VTCNews   `json:"article,omitzero"`
	Role    VTCRole   `json:"role,omitzero"`
	Member  VTCMember `json:"member,omitzero"`
	Event   Event     `json:"event,omitzero"`
}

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
	*VTCProfile
}

type VTCProfile struct {
	OwnerUsername string             `json:"ownerUsername"`
	Slogan        string             `json:"slogan"`
	Tag           string             `json:"tag"`
	Information   string             `json:"information"`
	Rules         string             `json:"rules"`
	Requirements  string             `json:"requirements"`
	Website       *string            `json:"website"`
	Socials       map[string]*string `json:"socials"`
	Games         map[string]bool    `json:"games"`
	DLCs          map[string]string  `json:"dlcs"`
	Recruitment   string             `json:"recruitment"`
	Language      string             `json:"language"`
	Languages     []string           `json:"languages"`
	Verified      bool               `json:"verified"`
	Validated     bool               `json:"validated"`
}

type VTCNews struct {
	ID             int        `json:"id"`
	Title          string     `json:"title"`
	ContentSummary string     `json:"contentSummary"`
	Content        *string    `json:"content,omitempty"`
	AuthorID       int        `json:"authorId"`
	Author         string     `json:"author"`
	Pinned         bool       `json:"pinned"`
	UpdatedAt      *time.Time `json:"updatedAt"`
	PublishedAt    *time.Time `json:"publishedAt"`
}

type VTCRole struct {
	ID        int        `json:"id"`
	Name      string     `json:"name"`
	Order     int        `json:"order"`
	Color     string     `json:"color"`
	Owner     bool       `json:"owner"`
	CreatedAt *time.Time `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

type VTCMember struct {
	TmpID     int        `json:"tmpId"`
	MemberID  int        `json:"memberId"`
	Name      string     `json:"name"`
	AvatarURL string     `json:"avatarUrl"`
	SteamID   string     `json:"steamId"`
	Roles     []VTCRole  `json:"roles"`
	RoleID    int        `json:"roleId"`
	Role      string     `json:"role"`
	IsOwner   bool       `json:"isOwner"`
	JoinDate  *time.Time `json:"joinDate"`
}

type VTCPartners struct {
	Partners             []VTCPartnership `json:"partners"`
	PendingRequestsCount int              `json:"pendingRequestsCount"`
}

type VTCPartnership struct {
	ID        int        `json:"id"`
	Status    string     `json:"status"`
	CreatedAt *time.Time `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
	Sender    VTC        `json:"sender"`
	Receiver  VTC        `json:"receiver"`
}
