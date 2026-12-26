package btn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ipQueryConfig struct {
	Endpoint                string `json:"endpoint"`
	IframeEndpoint          string `json:"iframe_endpoint"`
	LookupEndpoint          string `json:"lookup_endpoint"`
	CommentsEndpoint        string `json:"comments_endpoint"`
	CommentCountsEndpoint   string `json:"comment_counts_endpoint"`
	PoWCaptcha              bool   `json:"pow_captcha"`
	CommentCountsPoWCaptcha bool   `json:"comment_counts_pow_captcha"`
}

type cachedCount struct {
	count     int64
	expiresAt time.Time
}

type IPQueryClient struct {
	client *Client
	cfg    ipQueryConfig

	IframeEndpoint string

	countMu    sync.Mutex
	countCache map[string]cachedCount
	batchMu    sync.Mutex
}

func newIPQueryClient(c *Client, raw json.RawMessage) (*IPQueryClient, error) {
	var cfg ipQueryConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	return &IPQueryClient{
		client:         c,
		cfg:            cfg,
		IframeEndpoint: cfg.IframeEndpoint,
		countCache:     make(map[string]cachedCount),
	}, nil
}

func (q *IPQueryClient) QueryIP(ctx context.Context, ip string) (json.RawMessage, error) {
	if q.cfg.Endpoint == "" {
		return nil, &ErrUpstream{Status: http.StatusNotImplemented, Message: "ip_query endpoint not configured"}
	}
	u, err := appendQuery(q.cfg.Endpoint, map[string]string{"ip": ip})
	if err != nil {
		return nil, err
	}
	return q.doJSON(ctx, http.MethodGet, u, nil, q.cfg.PoWCaptcha)
}

func (q *IPQueryClient) Lookup(ctx context.Context, query string) (json.RawMessage, error) {
	if q.cfg.LookupEndpoint == "" {
		return nil, &ErrUpstream{Status: http.StatusNotImplemented, Message: "lookup_endpoint not configured"}
	}
	u, err := appendQuery(q.cfg.LookupEndpoint, map[string]string{"query": query})
	if err != nil {
		return nil, err
	}
	return q.doJSON(ctx, http.MethodGet, u, nil, q.cfg.PoWCaptcha)
}

func (q *IPQueryClient) ListComments(ctx context.Context, scope string, page, size int) (json.RawMessage, error) {
	if q.cfg.CommentsEndpoint == "" {
		return nil, &ErrUpstream{Status: http.StatusNotImplemented, Message: "comments_endpoint not configured"}
	}
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 50 {
		size = 5
	}
	u, err := appendQuery(q.cfg.CommentsEndpoint, map[string]string{
		"scope": scope,
		"page":  strconv.Itoa(page),
		"size":  strconv.Itoa(size),
	})
	if err != nil {
		return nil, err
	}
	return q.doJSON(ctx, http.MethodGet, u, nil, q.cfg.PoWCaptcha)
}

func (q *IPQueryClient) CreateComment(ctx context.Context, body json.RawMessage) (json.RawMessage, error) {
	if q.cfg.CommentsEndpoint == "" {
		return nil, &ErrUpstream{Status: http.StatusNotImplemented, Message: "comments_endpoint not configured"}
	}
	return q.doJSON(ctx, http.MethodPost, q.cfg.CommentsEndpoint, body, q.cfg.PoWCaptcha)
}

func (q *IPQueryClient) UpdateComment(ctx context.Context, id int64, body json.RawMessage) (json.RawMessage, error) {
	if q.cfg.CommentsEndpoint == "" {
		return nil, &ErrUpstream{Status: http.StatusNotImplemented, Message: "comments_endpoint not configured"}
	}
	target := strings.TrimRight(q.cfg.CommentsEndpoint, "/") + "/" + strconv.FormatInt(id, 10)
	return q.doJSON(ctx, http.MethodPut, target, body, q.cfg.PoWCaptcha)
}

func (q *IPQueryClient) DeleteComment(ctx context.Context, id int64) error {
	if q.cfg.CommentsEndpoint == "" {
		return &ErrUpstream{Status: http.StatusNotImplemented, Message: "comments_endpoint not configured"}
	}
	target := strings.TrimRight(q.cfg.CommentsEndpoint, "/") + "/" + strconv.FormatInt(id, 10)
	_, err := q.doJSON(ctx, http.MethodDelete, target, nil, q.cfg.PoWCaptcha)
	return err
}

func (q *IPQueryClient) QueryCommentCounts(ctx context.Context, ips []string) (map[string]int64, error) {
	if q.cfg.CommentCountsEndpoint == "" {
		return nil, &ErrUpstream{Status: http.StatusNotImplemented, Message: "comment_counts_endpoint not configured"}
	}
	if len(ips) == 0 || len(ips) > 50 {
		return nil, &ErrUpstream{Status: http.StatusBadRequest, Message: "expected between 1 and 50 IP addresses"}
	}
	now := time.Now()
	result := make(map[string]int64, len(ips))
	var missing []string

	q.countMu.Lock()
	for _, ip := range ips {
		if entry, ok := q.countCache[ip]; ok && now.Before(entry.expiresAt) {
			result[ip] = entry.count
		} else {
			missing = append(missing, ip)
		}
	}
	q.countMu.Unlock()

	if len(missing) == 0 {
		return result, nil
	}

	if !q.batchMu.TryLock() {
		return nil, &ErrUpstream{Status: http.StatusTooManyRequests, Message: "comment count batch already in progress"}
	}
	defer q.batchMu.Unlock()

	payload, err := json.Marshal(missing)
	if err != nil {
		return nil, err
	}
	raw, err := q.doJSON(ctx, http.MethodPost, q.cfg.CommentCountsEndpoint, payload, q.cfg.CommentCountsPoWCaptcha)
	if err != nil {
		return nil, err
	}
	var fetched map[string]int64
	if err := json.Unmarshal(raw, &fetched); err != nil {
		return nil, fmt.Errorf("invalid comment counts response: %w", err)
	}
	exp := time.Now().Add(time.Minute)
	q.countMu.Lock()
	if len(q.countCache) > 4096 {
		clear(q.countCache)
	}
	for _, ip := range missing {
		cnt := fetched[ip]
		q.countCache[ip] = cachedCount{count: cnt, expiresAt: exp}
		result[ip] = cnt
	}
	q.countMu.Unlock()
	return result, nil
}

func (q *IPQueryClient) doJSON(ctx context.Context, method, targetURL string, body []byte, requirePow bool) (json.RawMessage, error) {
	var r io.Reader
	if len(body) > 0 {
		r = bytes.NewReader(body)
	}
	req, err := q.client.newRequest(ctx, method, targetURL, r)
	if err != nil {
		return nil, err
	}
	if requirePow {
		if err := q.client.attachPoW(ctx, req, "ip_query"); err != nil {
			return nil, err
		}
	}
	resp, err := q.client.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return json.RawMessage(`{}`), nil
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errObj struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(respBody, &errObj)
		return nil, &ErrUpstream{Status: resp.StatusCode, Message: errObj.Message}
	}
	return json.RawMessage(respBody), nil
}
