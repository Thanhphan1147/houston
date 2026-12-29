// Package jira is a small Jira Cloud REST client covering what Houston needs
// to discover tickets: an authenticated JQL search against the current
// search/jql endpoint, with token pagination.
package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultFields are the issue fields Houston stores with each fetched ticket.
var DefaultFields = []string{
	"summary",
	"status",
	"priority",
	"issuetype",
	"components",
	"labels",
	"assignee",
	"created",
}

const maxPageSize = 100

// Config holds the Jira credentials.
type Config struct {
	BaseURL string
	Email   string
	Token   string
}

// ConfigFromEnv reads JIRA_BASE_URL, JIRA_USER_EMAIL (or JIRA_EMAIL) and
// JIRA_API_TOKEN from the environment.
func ConfigFromEnv() (Config, error) {
	email := os.Getenv("JIRA_USER_EMAIL")
	if email == "" {
		email = os.Getenv("JIRA_EMAIL")
	}
	cfg := Config{
		BaseURL: strings.TrimSpace(os.Getenv("JIRA_BASE_URL")),
		Email:   strings.TrimSpace(email),
		Token:   strings.TrimSpace(os.Getenv("JIRA_API_TOKEN")),
	}
	if cfg.BaseURL == "" || cfg.Email == "" || cfg.Token == "" {
		return Config{}, fmt.Errorf("jira: JIRA_BASE_URL, JIRA_USER_EMAIL and JIRA_API_TOKEN must be set")
	}
	return cfg, nil
}

// Issue is the subset of a Jira ticket Houston keeps.
type Issue struct {
	Key            string
	Summary        string
	Status         string
	StatusCategory string
	IssueType      string
	Priority       string
	Labels         []string
	Components     []string
	Created        string
	URL            string
}

// Client is a Jira Cloud REST client.
type Client struct {
	baseURL string
	email   string
	token   string
	http    *http.Client
}

// New builds a client from cfg. BaseURL is the site URL, e.g.
// https://example.atlassian.net.
func New(cfg Config) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" || strings.TrimSpace(cfg.Email) == "" || strings.TrimSpace(cfg.Token) == "" {
		return nil, fmt.Errorf("jira: base URL, email and API token are required")
	}
	return &Client{
		baseURL: base,
		email:   strings.TrimSpace(cfg.Email),
		token:   strings.TrimSpace(cfg.Token),
		http:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// SearchAll runs jql and returns up to max issues, following nextPageToken
// pagination. A max <= 0 means the default limit of 500 issues.
func (c *Client) SearchAll(ctx context.Context, jql string, fields []string, max int) ([]Issue, error) {
	if max <= 0 {
		max = 500
	}
	if len(fields) == 0 {
		fields = DefaultFields
	}
	issues := make([]Issue, 0)
	token := ""
	for len(issues) < max {
		pageSize := maxPageSize
		if remaining := max - len(issues); remaining < pageSize {
			pageSize = remaining
		}
		page, err := c.searchPage(ctx, jql, fields, pageSize, token)
		if err != nil {
			return nil, err
		}
		issues = append(issues, page.issues...)
		if page.isLast || page.nextToken == "" || page.nextToken == token {
			break
		}
		token = page.nextToken
	}
	if len(issues) > max {
		issues = issues[:max]
	}
	return issues, nil
}

type page struct {
	issues    []Issue
	nextToken string
	isLast    bool
}

type issueFields struct {
	Summary string `json:"summary"`
	Status  struct {
		Name           string `json:"name"`
		StatusCategory struct {
			Key  string `json:"key"`
			Name string `json:"name"`
		} `json:"statusCategory"`
	} `json:"status"`
	Priority struct {
		Name string `json:"name"`
	} `json:"priority"`
	IssueType struct {
		Name string `json:"name"`
	} `json:"issuetype"`
	Components []struct {
		Name string `json:"name"`
	} `json:"components"`
	Labels   []string `json:"labels"`
	Assignee *struct {
		AccountID string `json:"accountId"`
	} `json:"assignee"`
	Created string `json:"created"`
}

type searchResponse struct {
	Issues []struct {
		Key    string      `json:"key"`
		Fields issueFields `json:"fields"`
	} `json:"issues"`
	NextPageToken string `json:"nextPageToken"`
	IsLast        bool   `json:"isLast"`
}

func (c *Client) searchPage(ctx context.Context, jql string, fields []string, maxResults int, token string) (page, error) {
	params := url.Values{}
	params.Set("jql", jql)
	params.Set("maxResults", strconv.Itoa(maxResults))
	params.Set("fields", strings.Join(fields, ","))
	if token != "" {
		params.Set("nextPageToken", token)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/rest/api/3/search/jql?"+params.Encode(), nil)
	if err != nil {
		return page{}, fmt.Errorf("jira: build search request: %w", err)
	}
	req.SetBasicAuth(c.email, c.token)
	req.Header.Set("Accept", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return page{}, fmt.Errorf("jira: search %s: %w", c.baseURL, err)
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		detail := strings.TrimSpace(string(body))
		if detail == "" {
			return page{}, fmt.Errorf("jira: search returned %s", res.Status)
		}
		return page{}, fmt.Errorf("jira: search returned %s: %s", res.Status, detail)
	}

	var payload searchResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&payload); err != nil {
		return page{}, fmt.Errorf("jira: decode search response: %w", err)
	}

	out := page{nextToken: payload.NextPageToken, isLast: payload.IsLast}
	if len(payload.Issues) == 0 {
		out.isLast = true
	}
	for _, issue := range payload.Issues {
		out.issues = append(out.issues, c.issueFrom(issue.Key, issue.Fields))
	}
	return out, nil
}

func (c *Client) issueFrom(key string, fields issueFields) Issue {
	category := fields.Status.StatusCategory.Key
	if category == "" {
		category = fields.Status.StatusCategory.Name
	}
	if category == "" {
		category = "new"
	}
	components := make([]string, 0, len(fields.Components))
	for _, component := range fields.Components {
		components = append(components, component.Name)
	}
	labels := append([]string(nil), fields.Labels...)
	if labels == nil {
		labels = []string{}
	}
	summary := strings.TrimSpace(fields.Summary)
	if summary == "" {
		summary = "(no summary)"
	}
	issueType := fields.IssueType.Name
	if issueType == "" {
		issueType = "Ticket"
	}
	priority := fields.Priority.Name
	if priority == "" {
		priority = "None"
	}
	status := fields.Status.Name
	if status == "" {
		status = "Unknown"
	}
	return Issue{
		Key:            key,
		Summary:        summary,
		Status:         status,
		StatusCategory: category,
		IssueType:      issueType,
		Priority:       priority,
		Labels:         labels,
		Components:     components,
		Created:        fields.Created,
		URL:            c.baseURL + "/browse/" + url.PathEscape(key),
	}
}
