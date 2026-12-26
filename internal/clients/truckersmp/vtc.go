package truckersmp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type VTCGroups struct {
	Recent        []VTC `json:"recent"`
	Featured      []VTC `json:"featured"`
	FeaturedCover []VTC `json:"featured_cover"`
}

type VTC struct {
	ID            int                `json:"id"`
	Name          string             `json:"name"`
	OwnerID       int                `json:"owner_id"`
	OwnerUsername string             `json:"owner_username"`
	Slogan        string             `json:"slogan"`
	Tag           string             `json:"tag"`
	Logo          string             `json:"logo"`
	Cover         string             `json:"cover"`
	Information   string             `json:"information"`
	Rules         string             `json:"rules"`
	Requirements  string             `json:"requirements"`
	Website       *string            `json:"website"`
	Socials       map[string]*string `json:"socials"`
	Games         map[string]bool    `json:"games"`
	DLCs          EventDLCs          `json:"dlcs"`
	MembersCount  int                `json:"members_count"`
	Recruitment   string             `json:"recruitment"`
	Language      string             `json:"language"`
	Languages     []string           `json:"languages"`
	Verified      bool               `json:"verified"`
	Validated     bool               `json:"validated"`
	Created       *Timestamp         `json:"created"`
}

type VTCNews struct {
	ID             int        `json:"id"`
	Title          string     `json:"title"`
	ContentSummary string     `json:"content_summary"`
	Content        *string    `json:"content"`
	AuthorID       int        `json:"author_id"`
	Author         string     `json:"author"`
	Pinned         bool       `json:"pinned"`
	UpdatedAt      *Timestamp `json:"updated_at"`
	PublishedAt    *Timestamp `json:"published_at"`
}

type VTCRole struct {
	ID        int        `json:"id"`
	Name      string     `json:"name"`
	Order     int        `json:"order"`
	Color     string     `json:"color"`
	Owner     bool       `json:"owner"`
	CreatedAt *Timestamp `json:"created_at"`
	UpdatedAt *Timestamp `json:"updated_at"`
}

type VTCMember struct {
	MemberID      int         `json:"id"`
	UserID        int         `json:"user_id"`
	Username      string      `json:"username"`
	Avatar        string      `json:"avatar"`
	SteamID       json.Number `json:"steamID"`
	SteamID64     json.Number `json:"steamID64"`
	SteamLegacyID json.Number `json:"steam_id"`
	Roles         []VTCRole   `json:"roles"`
	RoleID        int         `json:"role_id"`
	Role          string      `json:"role"`
	IsOwner       bool        `json:"is_owner"`
	JoinDate      *Timestamp  `json:"joinDate"`
}

type VTCMembers struct {
	Members      []VTCMember `json:"members"`
	MembersCount int         `json:"members_count"`
}

type VTCPartners struct {
	Partners             []VTCPartnership `json:"partners"`
	PendingRequestsCount int              `json:"pending_requests_count"`
}

type VTCPartnership struct {
	ID        int        `json:"id"`
	Status    string     `json:"status"`
	CreatedAt *Timestamp `json:"created_at"`
	UpdatedAt *Timestamp `json:"updated_at"`
	Sender    VTC        `json:"sender"`
	Receiver  VTC        `json:"receiver"`
}

func (p *VTCPartners) UnmarshalJSON(data []byte) error {
	// The live API returns one object, while the published schema wraps it in an array.
	type group VTCPartners
	if data[0] != '[' {
		return json.Unmarshal(data, (*group)(p))
	}
	var groups []group
	if err := json.Unmarshal(data, &groups); err != nil {
		return err
	}
	*p = VTCPartners{}
	for _, g := range groups {
		p.Partners = append(p.Partners, g.Partners...)
		p.PendingRequestsCount += g.PendingRequestsCount
	}
	return nil
}

func getVTC[T any](ctx context.Context, c *Client, path string) (T, error) {
	var result envelope[*T]
	var zero T
	err := c.http.GetJSON(ctx, c.baseURL+"/v2/vtc"+path, nil, &result)
	if isStatus(err, http.StatusNotFound) || strings.Contains(result.Descriptor, "Page not found") {
		return zero, ErrVTCNotFound
	}
	if err != nil {
		return zero, err
	}
	if result.Error {
		return zero, &UpstreamError{Descriptor: result.Descriptor}
	}
	if result.Response == nil {
		return zero, errors.New("missing TruckersMP VTC response")
	}
	return *result.Response, nil
}

func (c *Client) VTCs(ctx context.Context) (VTCGroups, error) {
	return getVTC[VTCGroups](ctx, c, "")
}

func (c *Client) VTC(ctx context.Context, id int) (VTC, error) {
	return getVTC[VTC](ctx, c, fmt.Sprintf("/%d", id))
}

func (c *Client) VTCNews(ctx context.Context, id int) ([]VTCNews, error) {
	result, err := getVTC[struct {
		News []VTCNews `json:"news"`
	}](ctx, c, fmt.Sprintf("/%d/news", id))
	return result.News, err
}

func (c *Client) VTCArticle(ctx context.Context, id, newsID int) (VTCNews, error) {
	return getVTC[VTCNews](ctx, c, fmt.Sprintf("/%d/news/%d", id, newsID))
}

func (c *Client) VTCRoles(ctx context.Context, id int) ([]VTCRole, error) {
	result, err := getVTC[struct {
		Roles []VTCRole `json:"roles"`
	}](ctx, c, fmt.Sprintf("/%d/roles", id))
	return result.Roles, err
}

func (c *Client) VTCRole(ctx context.Context, id, roleID int) (VTCRole, error) {
	return getVTC[VTCRole](ctx, c, fmt.Sprintf("/%d/role/%d", id, roleID))
}

func (c *Client) VTCMembers(ctx context.Context, id int) (VTCMembers, error) {
	return getVTC[VTCMembers](ctx, c, fmt.Sprintf("/%d/members", id))
}

func (c *Client) VTCMember(ctx context.Context, vtcID, memberID int) (VTCMember, error) {
	return getVTC[VTCMember](ctx, c, fmt.Sprintf("/%d/member/%d", vtcID, memberID))
}

func (c *Client) VTCEvents(ctx context.Context, id int) ([]Event, error) {
	return getVTC[[]Event](ctx, c, fmt.Sprintf("/%d/events", id))
}

func (c *Client) VTCEvent(ctx context.Context, id, eventID int) (Event, error) {
	return getVTC[Event](ctx, c, fmt.Sprintf("/%d/events/%d", id, eventID))
}

func (c *Client) VTCAttendingEvents(ctx context.Context, id int) ([]Event, error) {
	return getVTC[[]Event](ctx, c, fmt.Sprintf("/%d/events/attending", id))
}

func (c *Client) VTCPartners(ctx context.Context, id int) (VTCPartners, error) {
	return getVTC[VTCPartners](ctx, c, fmt.Sprintf("/%d/partners", id))
}
