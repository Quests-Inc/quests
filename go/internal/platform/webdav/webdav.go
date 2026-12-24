// Package webdav is a minimal client for the file server that backs
// attachments. Quests keeps only metadata; the bytes live on WebDAV, and the
// credentials never leave the server — clients fetch through the API instead.
package webdav

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

var ErrNotFound = errors.New("webdav: not found")

// controlTimeout bounds short metadata calls (PING/MKCOL/DELETE/HEAD). Body transfers
// (PUT/GET) deliberately have no whole-request timeout: http.Client.Timeout would kill a
// slow download or upload mid-stream even while bytes are flowing.
const controlTimeout = 20 * time.Second

type Client struct {
	BaseURL string
	User    string
	Pass    string
	HTTP    *http.Client
}

func New(baseURL, user, pass string) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Starts after the request body is sent: catches a wedged server without capping transfer time.
	transport.ResponseHeaderTimeout = 2 * time.Minute
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		User:    user,
		Pass:    pass,
		HTTP:    &http.Client{Transport: transport},
	}
}

// Configured reports whether attachments can be stored at all.
func (c *Client) Configured() bool { return c != nil && c.BaseURL != "" }

// Ping is a cheap liveness check (HEAD, then OPTIONS if the host rejects HEAD).
// 404/405 still count as up — the server spoke. 401/403/5xx and network
// errors do not: attachments would fail the same way.
func (c *Client) Ping(ctx context.Context) error {
	if !c.Configured() {
		return fmt.Errorf("webdav: not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	for _, method := range []string{http.MethodHead, http.MethodOptions} {
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/", nil)
		if err != nil {
			return err
		}
		resp, err := c.do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusMethodNotAllowed:
			continue
		case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
			return fmt.Errorf("webdav: ping %s", resp.Status)
		case resp.StatusCode >= 500:
			return fmt.Errorf("webdav: ping %s", resp.Status)
		default:
			return nil
		}
	}
	return nil
}

// urlFor escapes each path segment separately: a filename may contain spaces
// or non-ASCII, but the slashes are structure, not content.
func (c *Client) urlFor(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return c.BaseURL + "/" + strings.Join(parts, "/")
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	if c.User != "" || c.Pass != "" {
		req.SetBasicAuth(c.User, c.Pass)
	}
	return c.HTTP.Do(req)
}

// MkcolAll creates every missing collection along dir. WebDAV MKCOL only
// creates one level at a time, and 405 means "already there".
func (c *Client) MkcolAll(ctx context.Context, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	parts := strings.Split(strings.Trim(dir, "/"), "/")
	for i := range parts {
		prefix := strings.Join(parts[:i+1], "/")
		req, err := http.NewRequestWithContext(ctx, "MKCOL", c.urlFor(prefix), nil)
		if err != nil {
			return err
		}
		resp, err := c.do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusCreated, http.StatusOK, http.StatusMethodNotAllowed, http.StatusConflict:
			// created, already exists, or parent missing — the next PUT tells us
		default:
			if resp.StatusCode >= 400 {
				return fmt.Errorf("webdav: MKCOL %s: %s", prefix, resp.Status)
			}
		}
	}
	return nil
}

func (c *Client) Put(ctx context.Context, path, contentType string, body io.Reader, size int64) error {
	if i := strings.LastIndex(strings.Trim(path, "/"), "/"); i > 0 {
		if err := c.MkcolAll(ctx, strings.Trim(path, "/")[:i]); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.urlFor(path), body)
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if size > 0 {
		req.ContentLength = size
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webdav: PUT %s: %s", path, resp.Status)
	}
	return nil
}

// Object is one GET, including a partial (206) response. The caller closes Body.
type Object struct {
	Status       int
	Length       string
	Range        string
	ETag         string
	LastModified string
	AcceptRanges string
	Body         io.ReadCloser
}

// Get returns the body; the caller closes it.
func (c *Client) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	obj, err := c.Open(ctx, path, "", "")
	if err != nil {
		return nil, err
	}
	return obj.Body, nil
}

// Open GETs path. rng and ifRange are forwarded as Range / If-Range headers when set,
// so a client can resume an interrupted download or a player can seek without fetching
// the whole file. 206 and 416 are returned as Object rather than errors.
func (c *Client) Open(ctx context.Context, path, rng, ifRange string) (Object, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.urlFor(path), nil)
	if err != nil {
		return Object{}, err
	}
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	if ifRange != "" {
		req.Header.Set("If-Range", ifRange)
	}
	resp, err := c.do(req)
	if err != nil {
		return Object{}, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return Object{}, ErrNotFound
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		resp.Body.Close()
		return Object{}, fmt.Errorf("webdav: GET %s: %s", path, resp.Status)
	}
	return Object{
		Status:       resp.StatusCode,
		Length:       resp.Header.Get("Content-Length"),
		Range:        resp.Header.Get("Content-Range"),
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		AcceptRanges: resp.Header.Get("Accept-Ranges"),
		Body:         resp.Body,
	}, nil
}

func (c *Client) Delete(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.urlFor(path), nil)
	if err != nil {
		return err
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webdav: DELETE %s: %s", path, resp.Status)
	}
	return nil
}

type Info struct {
	Size         int64
	LastModified time.Time
}

// Stat is a HEAD, not a PROPFIND: everything the "source changed" marker needs
// (Last-Modified, size) comes back in plain HTTP headers.
func (c *Client) Stat(ctx context.Context, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.urlFor(path), nil)
	if err != nil {
		return Info{}, err
	}
	resp, err := c.do(req)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Info{}, ErrNotFound
	}
	if resp.StatusCode >= 300 {
		return Info{}, fmt.Errorf("webdav: HEAD %s: %s", path, resp.Status)
	}
	info := Info{Size: resp.ContentLength}
	if lm := resp.Header.Get("Last-Modified"); lm != "" {
		if t, err := http.ParseTime(lm); err == nil {
			info.LastModified = t.UTC()
		}
	}
	return info, nil
}

// ListFiles recursively lists regular files under prefix using PROPFIND Depth: 1.
// Returns paths relative to BaseURL (without leading slash).
func (c *Client) ListFiles(ctx context.Context, prefix string) ([]string, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("webdav: not configured")
	}
	baseParsed, err := url.Parse(c.BaseURL)
	if err != nil {
		return nil, err
	}
	basePath := strings.TrimRight(baseParsed.Path, "/")

	root := strings.Trim(prefix, "/")
	queue := []string{root}
	seenDir := map[string]bool{root: true}
	var files []string

	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		entries, err := c.propfindDir(ctx, dir, basePath)
		if err != nil {
			if errors.Is(err, ErrNotFound) && dir == root {
				return nil, nil
			}
			return nil, err
		}
		for _, e := range entries {
			if e.isDir {
				if e.rel == dir || e.rel == "" || seenDir[e.rel] {
					continue
				}
				seenDir[e.rel] = true
				queue = append(queue, e.rel)
			} else if e.rel != "" {
				files = append(files, e.rel)
			}
		}
	}
	return files, nil
}

type davEntry struct {
	rel   string
	isDir bool
}

func (c *Client) propfindDir(ctx context.Context, dir, basePath string) ([]davEntry, error) {
	pctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	target := c.BaseURL + "/"
	if dir != "" {
		target = c.urlFor(dir) + "/"
	}
	body := `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind>`
	req, err := http.NewRequestWithContext(pctx, "PROPFIND", target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, ErrNotFound
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusMultiStatus {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("webdav: PROPFIND %s: %s", dir, resp.Status)
	}
	var ms struct {
		Responses []struct {
			Href     string `xml:"href"`
			PropStat []struct {
				Prop struct {
					ResourceType struct {
						Collection *struct{} `xml:"collection"`
					} `xml:"resourcetype"`
				} `xml:"prop"`
			} `xml:"propstat"`
		} `xml:"response"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, fmt.Errorf("webdav: PROPFIND decode %s: %w", dir, err)
	}
	var out []davEntry
	for _, r := range ms.Responses {
		u, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		p := u.Path
		if basePath != "" && strings.HasPrefix(p, basePath) {
			p = strings.TrimPrefix(p, basePath)
		}
		rel := strings.Trim(path.Clean("/"+p), "/")
		isDir := false
		for _, ps := range r.PropStat {
			if ps.Prop.ResourceType.Collection != nil {
				isDir = true
				break
			}
		}
		out = append(out, davEntry{rel: rel, isDir: isDir})
	}
	return out, nil
}
