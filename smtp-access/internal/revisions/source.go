package revisions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/sony/gobreaker/v2"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/platform"
)

const (
	fetchTime = 2 * time.Second
	// Far above the largest set of settings, but it protects the memory of this server.
	maxAnswer = 64 << 20
)

// List says which revisions this server may use.
type List struct {
	// 0 before the first applied revision.
	NewestApplied Number `json:"newestApplied"`
	// The newest applied revision and each newer published one, sorted.
	Revisions []Number `json:"revisions"`
	// Those that a mail server refused.
	Refused []Number `json:"refused"`
}

// Source gives the published revisions.
type Source interface {
	List(ctx context.Context) (List, error)
	Revision(ctx context.Context, number Number) ([]byte, error)
}

// Client fetches from config-read. The mesh encrypts the calls. Only one goroutine may use it.
type Client struct {
	address string
	http    *http.Client
	breaker *gobreaker.CircuitBreaker[*answer]
	last    List
	tag     string
}

type answer struct {
	status int
	tag    string
	body   []byte
}

// NewClient prepares the calls to this address, e.g. http://config-read:8081.
func NewClient(address string) *Client {
	return &Client{
		address: address,
		http:    &http.Client{Timeout: fetchTime},
		breaker: gobreaker.NewCircuitBreaker[*answer](gobreaker.Settings{
			Name:        "config-read",
			Timeout:     2 * time.Second,
			ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
		}),
	}
}

// List asks for the list, and gets it only if it changed.
func (c *Client) List(ctx context.Context) (List, error) {
	got, err := c.get(ctx, "/publishedRevisions", c.tag)
	if err != nil {
		return List{}, fmt.Errorf("fetch the list of revisions: %w", err)
	}
	if got.status == http.StatusNotModified {
		return c.last, nil
	}
	var list List
	if err := json.Unmarshal(got.body, &list); err != nil {
		return List{}, fmt.Errorf("read the list of revisions: %w", err)
	}
	slices.Sort(list.Revisions)
	c.last, c.tag = list, got.tag
	return list, nil
}

// Revision fetches one revision.
func (c *Client) Revision(ctx context.Context, number Number) ([]byte, error) {
	got, err := c.get(ctx, "/publishedRevisions/"+number.String(), "")
	if err != nil {
		return nil, fmt.Errorf("fetch the revision %d: %w", number, err)
	}
	return got.body, nil
}

func (c *Client) get(ctx context.Context, path, tag string) (*answer, error) {
	return c.breaker.Execute(func() (*answer, error) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.address+path, http.NoBody)
		if err != nil {
			return nil, err
		}
		if tag != "" {
			request.Header.Set("If-None-Match", tag)
		}
		if trace, found := platform.TraceFrom(ctx); found {
			trace.SetHeader(request.Header)
		}
		response, err := c.http.Do(request)
		if err != nil {
			return nil, err
		}
		return readAnswer(response, tag != "")
	})
}

func readAnswer(response *http.Response, conditional bool) (got *answer, err error) {
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK && (!conditional || response.StatusCode != http.StatusNotModified) {
		return nil, fmt.Errorf("answer %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxAnswer {
		return nil, errors.New("the answer is too large")
	}
	return &answer{response.StatusCode, response.Header.Get("ETag"), body}, nil
}
