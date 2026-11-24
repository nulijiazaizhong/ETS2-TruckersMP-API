package truckersmp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

var ErrEventNotFound = errors.New("TruckersMP event not found")

type EventDLCs map[string]string

func (d *EventDLCs) UnmarshalJSON(data []byte) error {
	if string(data) == "[]" {
		*d = EventDLCs{}
		return nil
	}
	type raw EventDLCs
	var value raw
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*d = EventDLCs(value)
	return nil
}

type Event struct {
	ID        int `json:"id"`
	EventType struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	} `json:"event_type"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Game   string `json:"game"`
	Server struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"server"`
	Language  string `json:"language"`
	Departure struct {
		Location string `json:"location"`
		City     string `json:"city"`
	} `json:"departure"`
	Arrive struct {
		Location string `json:"location"`
		City     string `json:"city"`
	} `json:"arrive"`
	MeetupAt     *Timestamp `json:"meetup_at"`
	StartAt      *Timestamp `json:"start_at"`
	Banner       string     `json:"banner"`
	Map          string     `json:"map"`
	Description  string     `json:"description"`
	Rule         string     `json:"rule"`
	VoiceLink    string     `json:"voice_link"`
	ExternalLink string     `json:"external_link"`
	Featured     string     `json:"featured"`
	VTC          struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"vtc"`
	User struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
	} `json:"user"`
	Attendances struct {
		Confirmed      int `json:"confirmed"`
		Unsure         int `json:"unsure"`
		VTCs           int `json:"vtcs"`
		ConfirmedUsers []struct {
			ID        int        `json:"id"`
			Username  string     `json:"username"`
			Following bool       `json:"following"`
			CreatedAt *Timestamp `json:"created_at"`
			UpdatedAt *Timestamp `json:"updated_at"`
		} `json:"confirmed_users"`
		ConfirmedVTCs []struct {
			ID        int        `json:"id"`
			Name      string     `json:"name"`
			Following bool       `json:"following"`
			CreatedAt *Timestamp `json:"created_at"`
			UpdatedAt *Timestamp `json:"updated_at"`
		} `json:"confirmed_vtcs"`
		UnsureUsers []struct {
			ID        int        `json:"id"`
			Username  string     `json:"username"`
			Following bool       `json:"following"`
			CreatedAt *Timestamp `json:"created_at"`
			UpdatedAt *Timestamp `json:"updated_at"`
		} `json:"unsure_users"`
	} `json:"attendances"`
	DLCs      EventDLCs  `json:"dlcs"`
	URL       string     `json:"url"`
	CreatedAt *Timestamp `json:"created_at"`
	UpdatedAt *Timestamp `json:"updated_at"`
}

type EventGroups struct {
	Featured []Event `json:"featured"`
	Today    []Event `json:"today"`
	Now      []Event `json:"now"`
	Upcoming []Event `json:"upcoming"`
}

type EventSlot struct {
	Number      int    `json:"number"`
	Name        string `json:"name"`
	ImageURL    string `json:"image_url"`
	TotalSpaces int    `json:"total_spaces"`
	Available   bool   `json:"available"`
	Eligibility string `json:"eligibility"`
	Requesters  []struct {
		ID                int    `json:"id"`
		Name              string `json:"name"`
		LogoURL           string `json:"logo_url"`
		ExpectedAttendees int    `json:"expected_attendees"`
	} `json:"requesters"`
}

func (c *Client) Events(ctx context.Context) (EventGroups, error) {
	var result envelope[EventGroups]
	if err := c.http.GetJSON(ctx, c.baseURL+"/v2/events", nil, &result); err != nil {
		return EventGroups{}, err
	}
	if bool(result.Error) {
		return EventGroups{}, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) Event(ctx context.Context, id int) (Event, error) {
	var result envelope[Event]
	err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/events/%d", c.baseURL, id), nil, &result)
	if isEventNotFound(err, result.Descriptor) {
		return Event{}, ErrEventNotFound
	}
	if err != nil {
		return Event{}, err
	}
	if bool(result.Error) {
		return Event{}, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) EventSlots(ctx context.Context, id int) ([]EventSlot, error) {
	var result envelope[[]EventSlot]
	err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/events/%d/slots", c.baseURL, id), nil, &result)
	if isEventNotFound(err, result.Descriptor) {
		return nil, ErrEventNotFound
	}
	if err != nil {
		return nil, err
	}
	if bool(result.Error) {
		return nil, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) UserEvents(ctx context.Context, id int) ([]Event, error) {
	var result envelope[[]Event]
	err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/events/user/%d", c.baseURL, id), nil, &result)
	if isEventNotFound(err, result.Descriptor) {
		return nil, ErrEventNotFound
	}
	if err != nil {
		return nil, err
	}
	if bool(result.Error) {
		return nil, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func isEventNotFound(err error, descriptor string) bool {
	return isStatus(err, http.StatusNotFound) || strings.Contains(descriptor, "Page not found") || strings.Contains(errorText(err), "Page not found")
}
