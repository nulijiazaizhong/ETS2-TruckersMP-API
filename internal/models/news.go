package models

import "time"

type NewsItem struct {
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	Source      string    `json:"source"`
	SourceName  string    `json:"sourceName"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Content     string    `json:"content"`
	Image       string    `json:"image"`
	Link        string    `json:"link"`
	ArticleURL  string    `json:"articleUrl"`
	ShareURL    string    `json:"shareUrl"`
	PublishedAt time.Time `json:"publishedAt"`
	Author      string    `json:"author"`
	Categories  []string  `json:"categories"`
}
