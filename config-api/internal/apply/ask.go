package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/sony/gobreaker/v2"

	"github.com/Scrollout/scrollout-f2/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
)

const (
	askTime = 2 * time.Second
	// More than enough for the revisions that can wait at the same time.
	maxAnswer = 1 << 20
)

// Finder gives the base address of each mail server that must take the settings, e.g. http://10.42.0.7:8081.
// It returns an error if one of them does not run.
type Finder interface {
	Addresses(ctx context.Context) ([]string, error)
}

// Client asks the mail servers over HTTP.
type Client struct {
	finder  Finder
	http    *http.Client
	breaker *gobreaker.CircuitBreaker[[]State]
}

// NewClient prepares the calls. The mesh encrypts them.
func NewClient(finder Finder) *Client {
	return &Client{
		finder: finder,
		http:   &http.Client{Timeout: askTime},
		breaker: gobreaker.NewCircuitBreaker[[]State](gobreaker.Settings{
			Name:        "mail servers",
			Timeout:     2 * time.Second,
			ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
		}),
	}
}

// States asks one server after the other.
func (c *Client) States(ctx context.Context) ([]State, error) {
	return c.breaker.Execute(func() ([]State, error) {
		addresses, err := c.finder.Addresses(ctx)
		if err != nil {
			return nil, err
		}
		if len(addresses) == 0 {
			// Otherwise, "each mail server uses it" would be true without any server.
			return nil, errors.New("there is no mail server")
		}
		states := make([]State, 0, len(addresses))
		for _, address := range addresses {
			state, err := c.ask(ctx, address)
			if err != nil {
				return nil, fmt.Errorf("mail server %s: %w", address, err)
			}
			states = append(states, state)
		}
		return states, nil
	})
}

func (c *Client) ask(ctx context.Context, address string) (state State, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/revisionState", http.NoBody)
	if err != nil {
		return State{}, err
	}
	if trace, found := platform.TraceFrom(ctx); found {
		trace.SetHeader(request.Header)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return State{}, err
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return State{}, fmt.Errorf("answer %d", response.StatusCode)
	}
	return readState(io.LimitReader(response.Body, maxAnswer))
}

// readState reads the model RevisionState of contracts/published-revisions.tsp.
func readState(body io.Reader) (State, error) {
	var answer struct {
		Current domain.RevisionNumber `json:"current"`
		Refused []struct {
			Revision domain.RevisionNumber `json:"revision"`
			Reason   string                `json:"reason"`
		} `json:"refused"`
		Removed []domain.RevisionNumber `json:"removed"`
	}
	if err := json.NewDecoder(body).Decode(&answer); err != nil {
		return State{}, fmt.Errorf("read the answer: %w", err)
	}
	state := State{Current: answer.Current, Refused: map[domain.RevisionNumber]string{}, Removed: answer.Removed}
	for _, refused := range answer.Refused {
		state.Refused[refused.Revision] = refused.Reason
	}
	return state, nil
}
