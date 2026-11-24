package models

import "time"

type EventCollection struct {
	Featured []Event `json:"featured"`
	Today    []Event `json:"today"`
	Now      []Event `json:"now"`
	Upcoming []Event `json:"upcoming"`
}

type Event struct {
	ID           int               `json:"id"`
	EventType    EventType         `json:"eventType"`
	Name         string            `json:"name"`
	Slug         string            `json:"slug"`
	Game         string            `json:"game"`
	Server       EventServer       `json:"server"`
	Language     string            `json:"language"`
	Departure    EventLocation     `json:"departure"`
	Arrive       EventLocation     `json:"arrive"`
	MeetupAt     *time.Time        `json:"meetupAt"`
	StartAt      *time.Time        `json:"startAt"`
	Banner       string            `json:"banner"`
	Map          string            `json:"map"`
	Description  string            `json:"description"`
	Rule         string            `json:"rule"`
	VoiceLink    string            `json:"voiceLink"`
	ExternalLink string            `json:"externalLink"`
	Featured     string            `json:"featured"`
	VTC          EventVTC          `json:"vtc"`
	User         EventCreator      `json:"user"`
	Attendances  EventAttendances  `json:"attendances"`
	DLCs         map[string]string `json:"dlcs"`
	URL          string            `json:"url"`
	CreatedAt    *time.Time        `json:"createdAt"`
	UpdatedAt    *time.Time        `json:"updatedAt"`
}

type EventType struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type EventServer struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type EventLocation struct {
	Location string `json:"location"`
	City     string `json:"city"`
}

type EventVTC struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type EventCreator struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

type EventAttendances struct {
	Confirmed      int                   `json:"confirmed"`
	Unsure         int                   `json:"unsure"`
	VTCs           int                   `json:"vtcs"`
	ConfirmedUsers []EventAttendanceUser `json:"confirmedUsers,omitempty"`
	ConfirmedVTCs  []EventAttendanceVTC  `json:"confirmedVtcs,omitempty"`
	UnsureUsers    []EventAttendanceUser `json:"unsureUsers,omitempty"`
}

type EventAttendanceUser struct {
	ID        int        `json:"id"`
	Username  string     `json:"username"`
	Following bool       `json:"following"`
	CreatedAt *time.Time `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

type EventAttendanceVTC struct {
	ID        int        `json:"id"`
	Name      string     `json:"name"`
	Following bool       `json:"following"`
	CreatedAt *time.Time `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

type EventSlot struct {
	Number      int                  `json:"number"`
	Name        string               `json:"name"`
	ImageURL    string               `json:"imageUrl"`
	TotalSpaces int                  `json:"totalSpaces"`
	Available   bool                 `json:"available"`
	Eligibility string               `json:"eligibility"`
	Requesters  []EventSlotRequester `json:"requesters"`
}

type EventSlotRequester struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	LogoURL           string `json:"logoUrl"`
	ExpectedAttendees int    `json:"expectedAttendees"`
}
