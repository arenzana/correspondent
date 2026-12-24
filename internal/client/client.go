// Package client talks to a Correspondent server's /api/v1 with a personal
// API token. It is what the corr CLI and its MCP server use; the types here
// are the wire format, kept independent of the server's internals.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	Server string // e.g. https://rss.example.org
	Token  string // corr_…
	HTTP   *http.Client
	// UserAgent identifies the client to the server.
	UserAgent string
}

// Error is an error the server returned.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Kinds of failure, for exit codes.
var (
	ErrAuth        = errors.New("authentication")
	ErrNotFound    = errors.New("not found")
	ErrUnavailable = errors.New("server unavailable")
)

// Is maps HTTP statuses onto the kinds above.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrAuth:
		return e.Status == 401 || e.Status == 403
	case ErrNotFound:
		return e.Status == 404
	case ErrUnavailable:
		return e.Status >= 500 || e.Status == 429
	}
	return false
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	if c.Server == "" {
		return &Error{Status: 401, Message: "no server set: run corr auth login, or set CORR_SERVER and CORR_TOKEN"}
	}
	var body io.Reader
	contentType := "application/json"
	switch v := in.(type) {
	case nil:
	case []byte: // sent as is (OPML)
		body, contentType = bytes.NewReader(v), "text/xml"
	default:
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Server, "/")+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if resp.StatusCode >= 300 {
		var e struct{ Error string }
		json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("the server answered %d", resp.StatusCode)
		}
		return &Error{Status: resp.StatusCode, Message: e.Error}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = data
		return nil
	}
	return json.Unmarshal(data, out)
}

// --- types (the wire format) -------------------------------------------------

type Me struct {
	Username string          `json:"username"`
	Role     string          `json:"role"`
	Version  string          `json:"version"`
	Prefs    json.RawMessage `json:"prefs"`
}

// Theme is the reader's web theme: auto, sun, day, evening or night.
func (m Me) Theme() string {
	var p struct{ Theme string }
	json.Unmarshal(m.Prefs, &p)
	return p.Theme
}

type Folder struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Unread int    `json:"unread"`
}

type Feed struct {
	ID          int64  `json:"id"`
	FolderID    *int64 `json:"folderId"`
	URL         string `json:"url"`
	SiteURL     string `json:"siteUrl"`
	Title       string `json:"title"`
	Description string `json:"description"`
	LastFetchAt int64  `json:"lastFetchAt"`
	ErrorCount  int    `json:"errorCount"`
	LastError   string `json:"lastError"`
	Paused      bool   `json:"paused"`
	Notify      bool   `json:"notify"`
	FullText    bool   `json:"fullText"`
	Page        bool   `json:"page"`
	Unread      int    `json:"unread"`
	Total       int    `json:"total"`
	Starred     int    `json:"starred"`
	LatestAt    int64  `json:"latestAt"`
}

type Counts struct {
	Unread  int    `json:"unread"`
	Starred int    `json:"starred"`
	Today   int    `json:"today"`
	Newest  string `json:"newest"`
}

// Search is a saved search, kept in the sidebar like a folder.
type Search struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Query  string `json:"query"`
	Unread int    `json:"unread"`
}

type Tree struct {
	Folders  []Folder `json:"folders"`
	Feeds    []Feed   `json:"feeds"`
	Counts   Counts   `json:"counts"`
	Searches []Search `json:"searches"`
}

// Arrived is when the entry reached the server: its ID is that moment in
// microseconds, and lists are in this order.
func (e Entry) Arrived() time.Time {
	us, _ := strconv.ParseInt(e.ID, 10, 64)
	return time.UnixMicro(us)
}

type Entry struct {
	ID          string `json:"id"`
	FeedID      int64  `json:"feedId"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Content     string `json:"content,omitempty"`
	Excerpt     string `json:"excerpt"`
	ImageURL    string `json:"imageUrl"`
	PublishedAt int64  `json:"publishedAt"`
	Read        bool   `json:"read"`
	Starred     bool   `json:"starred"`
	FullText    bool   `json:"fullText"`
	Audio       bool   `json:"audio"`             // read-aloud audio exists
	Summary     string `json:"summary,omitempty"` // shared summary, if anyone made one
}

type Candidate struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	SiteURL     string   `json:"siteUrl"`
	ItemCount   int      `json:"itemCount"`
	LatestAt    int64    `json:"latestAt"`
	Page        bool     `json:"page,omitempty"`
	Method      string   `json:"method,omitempty"`
	Shared      bool     `json:"shared,omitempty"`
	Text        bool     `json:"text,omitempty"` // a text file, followed for its changes
	Sample      []string `json:"sample,omitempty"`
}

// --- calls -------------------------------------------------------------------

func (c *Client) Me(ctx context.Context) (Me, error) {
	var m Me
	return m, c.do(ctx, "GET", "/me", nil, &m)
}

func (c *Client) Tree(ctx context.Context) (Tree, error) {
	var t Tree
	return t, c.do(ctx, "GET", "/tree", nil, &t)
}

// Query selects articles: View is unread, starred, today or all; FeedID or
// FolderID narrow it; Search matches title, excerpt, author and text.
type Query struct {
	View     string
	FeedID   int64
	FolderID int64
	Search   string
	Limit    int
	Cursor   string
	Oldest   bool
	Content  bool
}

type Page struct {
	Entries []Entry `json:"entries"`
	Cursor  string  `json:"cursor"`
}

func (c *Client) Entries(ctx context.Context, q Query) (Page, error) {
	v := url.Values{}
	if q.View != "" {
		v.Set("view", q.View)
	}
	if q.FeedID != 0 {
		v.Set("feed", strconv.FormatInt(q.FeedID, 10))
	}
	if q.FolderID != 0 {
		v.Set("folder", strconv.FormatInt(q.FolderID, 10))
	}
	if q.Search != "" {
		v.Set("q", q.Search)
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Cursor != "" {
		v.Set("cursor", q.Cursor)
	}
	if q.Oldest {
		v.Set("order", "oldest")
	}
	if q.Content {
		v.Set("content", "1")
	}
	var p Page
	if err := c.do(ctx, "GET", "/entries?"+v.Encode(), nil, &p); err != nil {
		return p, err
	}
	if p.Entries == nil {
		p.Entries = []Entry{}
	}
	return p, nil
}

func (c *Client) Entry(ctx context.Context, id string) (Entry, error) {
	var r struct{ Entry Entry }
	err := c.do(ctx, "GET", "/entries/"+url.PathEscape(id), nil, &r)
	return r.Entry, err
}

// FullArticle fetches the article from its web page.
func (c *Client) FullArticle(ctx context.Context, id string) (Entry, error) {
	var r struct{ Entry Entry }
	err := c.do(ctx, "POST", "/entries/"+url.PathEscape(id)+"/full", nil, &r)
	return r.Entry, err
}

// SetState applies read, unread, star or unstar; it returns how many changed.
func (c *Client) SetState(ctx context.Context, action string, ids []string) (int, error) {
	var r struct{ Changed int }
	err := c.do(ctx, "POST", "/entries/state", map[string]any{"action": action, "ids": ids}, &r)
	return r.Changed, err
}

// MarkAllRead marks everything in a feed, folder or view read, up to the
// newest article now on the server; with search, only what matches it.
func (c *Client) MarkAllRead(ctx context.Context, feedID, folderID int64, view, search string) (int, error) {
	t, err := c.Tree(ctx)
	if err != nil {
		return 0, err
	}
	body := map[string]string{"before": t.Counts.Newest, "view": view}
	if search != "" {
		body["q"] = search
	}
	if feedID != 0 {
		body["feed"] = strconv.FormatInt(feedID, 10)
	}
	if folderID != 0 {
		body["folder"] = strconv.FormatInt(folderID, 10)
	}
	var r struct{ IDs []string }
	// The request runs first: len would otherwise read the empty list.
	err = c.do(ctx, "POST", "/entries/mark-all-read", body, &r)
	return len(r.IDs), err
}

// Summarize returns an article's short summary: the shared one, or one
// written now by the reader's AI (which counts toward its daily limit).
func (c *Client) Summarize(ctx context.Context, id string) (string, error) {
	var r struct{ Summary string }
	err := c.do(ctx, "POST", "/entries/"+url.PathEscape(id)+"/summary", nil, &r)
	return r.Summary, err
}

// Integration is a service the reader sends articles to.
type Integration struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	SendStarred bool   `json:"sendStarred"`
	LastError   string `json:"lastError,omitempty"`
}

// Delivery is an article sent, or being sent, to an integration.
type Delivery struct {
	ID            int64  `json:"id"`
	IntegrationID int64  `json:"integrationId"`
	State         string `json:"state"`
	Error         string `json:"error,omitempty"`
	Remote        string `json:"remote,omitempty"`
}

// Integrations lists the reader's services (added in Settings on the web).
func (c *Client) Integrations(ctx context.Context) ([]Integration, error) {
	var r struct{ Integrations []Integration }
	err := c.do(ctx, "GET", "/integrations", nil, &r)
	if r.Integrations == nil {
		r.Integrations = []Integration{}
	}
	return r.Integrations, err
}

// Send queues an article for one of the reader's services; the server
// sends it, retrying while the service is down.
func (c *Client) Send(ctx context.Context, id string, integration int64) (Delivery, error) {
	var r struct{ Delivery Delivery }
	err := c.do(ctx, "POST", "/entries/"+url.PathEscape(id)+"/send", map[string]string{"integration": strconv.FormatInt(integration, 10)}, &r)
	return r.Delivery, err
}

// Deliveries says where an article was sent, or is being sent.
func (c *Client) Deliveries(ctx context.Context, id string) ([]Delivery, error) {
	var r struct{ Deliveries []Delivery }
	err := c.do(ctx, "GET", "/entries/"+url.PathEscape(id)+"/deliveries", nil, &r)
	return r.Deliveries, err
}

// SaveSearch keeps a search in the sidebar; saving the same query renames it.
func (c *Client) SaveSearch(ctx context.Context, query, name string) (Search, error) {
	var r struct{ Search Search }
	err := c.do(ctx, "POST", "/searches", map[string]string{"query": query, "name": name}, &r)
	return r.Search, err
}

func (c *Client) RenameSearch(ctx context.Context, id int64, name string) error {
	return c.do(ctx, "PATCH", "/searches/"+strconv.FormatInt(id, 10), map[string]string{"name": name}, nil)
}

func (c *Client) DeleteSearch(ctx context.Context, id int64) error {
	return c.do(ctx, "DELETE", "/searches/"+strconv.FormatInt(id, 10), nil, nil)
}

func (c *Client) Discover(ctx context.Context, address string) ([]Candidate, error) {
	var r struct{ Candidates []Candidate }
	err := c.do(ctx, "POST", "/discover", map[string]string{"url": address}, &r)
	return r.Candidates, err
}

// DiscoverAI asks the server for a parser written by the reader's AI.
func (c *Client) DiscoverAI(ctx context.Context, address string) ([]Candidate, error) {
	var r struct{ Candidates []Candidate }
	err := c.do(ctx, "POST", "/discover/ai", map[string]string{"url": address}, &r)
	return r.Candidates, err
}

// Subscribe follows a feed (or, with page, a page read by its parser).
func (c *Client) Subscribe(ctx context.Context, address, title, folder string, page bool) (int64, error) {
	var r struct{ ID int64 }
	err := c.do(ctx, "POST", "/feeds", map[string]any{"url": address, "title": title, "folderName": folder, "page": page}, &r)
	return r.ID, err
}

// FeedPatch changes a feed; nil fields are left as they are.
type FeedPatch struct {
	Title      *string `json:"title,omitempty"`
	FolderName string  `json:"folderName,omitempty"`
	NoFolder   bool    `json:"noFolder,omitempty"`
	Paused     *bool   `json:"paused,omitempty"`
	Notify     *bool   `json:"notify,omitempty"`
	FullText   *bool   `json:"fullText,omitempty"`
	URL        *string `json:"url,omitempty"`
}

func (c *Client) UpdateFeed(ctx context.Context, id int64, p FeedPatch) error {
	return c.do(ctx, "PATCH", fmt.Sprintf("/feeds/%d", id), p, nil)
}

func (c *Client) DeleteFeed(ctx context.Context, id int64) error {
	return c.do(ctx, "DELETE", fmt.Sprintf("/feeds/%d", id), nil, nil)
}

func (c *Client) RefreshFeed(ctx context.Context, id int64) error {
	return c.do(ctx, "POST", fmt.Sprintf("/feeds/%d/refresh", id), nil, nil)
}

func (c *Client) CreateFolder(ctx context.Context, name string) (int64, error) {
	var r struct{ ID int64 }
	err := c.do(ctx, "POST", "/folders", map[string]string{"name": name}, &r)
	return r.ID, err
}

func (c *Client) RenameFolder(ctx context.Context, id int64, name string) error {
	return c.do(ctx, "PATCH", fmt.Sprintf("/folders/%d", id), map[string]string{"name": name}, nil)
}

func (c *Client) DeleteFolder(ctx context.Context, id int64) error {
	return c.do(ctx, "DELETE", fmt.Sprintf("/folders/%d", id), nil, nil)
}

// ExportOPML returns the reader's subscriptions as OPML.
func (c *Client) ExportOPML(ctx context.Context) ([]byte, error) {
	var b []byte
	return b, c.do(ctx, "GET", "/opml", nil, &b)
}

// Audio returns the article read aloud, as MP3: existing audio, or new
// audio made with the reader's own text-to-speech key (which can take a
// minute for a long article).
func (c *Client) Audio(ctx context.Context, id string) ([]byte, error) {
	var r struct{ URL string }
	if err := c.do(ctx, "POST", "/entries/"+url.PathEscape(id)+"/audio", nil, &r); err != nil {
		return nil, err
	}
	var mp3 []byte
	return mp3, c.do(ctx, "GET", "/entries/"+url.PathEscape(id)+"/audio", nil, &mp3)
}

// Login exchanges a username and password for a token.
func (c *Client) Login(ctx context.Context, username, password, name, scope string) (token, user string, err error) {
	var r struct {
		Token    string
		Username string
	}
	err = c.do(ctx, "POST", "/tokens/login", map[string]string{"username": username, "password": password, "name": name, "scope": scope}, &r)
	return r.Token, r.Username, err
}

// Logout revokes the client's own token.
func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, "DELETE", "/tokens/current", nil, nil)
}

// ImportOPML subscribes to every feed in an OPML file.
func (c *Client) ImportOPML(ctx context.Context, opml []byte) (int, error) {
	var r struct{ Added int }
	err := c.do(ctx, "POST", "/opml", opml, &r)
	return r.Added, err
}
