package apply_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/postgrestest"
)

// PostgreSQL applies its own time limit only while it still answers (FR-051).
func TestRunContinuesAfterASilentConnection(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	proxy := postgrestest.NewProxy(t, s.database.Database)
	var newest atomic.Int64
	uses := statesFunc(func() ([]apply.State, error) {
		return []apply.State{{Current: settings.RevisionNumber(newest.Load())}}, nil
	})
	log := &logged{}
	worker := expect.Must(apply.NewWorker(slog.New(slog.NewTextHandler(log, nil)), s.through(t, proxy.Address), uses))
	ctx, stop := context.WithCancel(t.Context())
	var group sync.WaitGroup
	group.Go(func() { _ = worker.Run(ctx) })
	defer group.Wait()
	defer stop()
	becomesApplied := func(name string) {
		number := s.add(t, name)
		newest.Store(int64(number))
		for end := time.Now().Add(12 * time.Second); s.results(t, number) != "applied"; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the change of %s stays %q", name, s.results(t, number))
			}
		}
	}
	becomesApplied("a.example")
	proxy.Silence()
	becomesApplied("b.example")
	// smtp-access logs its rounds with the same field.
	if !regexp.MustCompile(`the round failed and starts again.* waitMs=\d+`).MatchString(log.String()) {
		t.Errorf("the log does not name the failed round with its wait: %s", log)
	}
}

// The waits of the circuit breaker and of the worker add up. FR-051 permits 5 s for all steps of a change together,
// and the steps without a fault need at most 3 s of them (research.md, R11).
func TestAChangeIsFastAfterPostgreSQLReturns(t *testing.T) {
	t.Parallel()
	const outage, longest = 8 * time.Second, 2500 * time.Millisecond
	// The waits are random, so several workers show the long ones.
	for range 6 {
		_ = t.Run("worker", func(t *testing.T) {
			t.Parallel()
			s := newSystem(t)
			proxy := postgrestest.NewProxy(t, s.database.Database)
			var newest atomic.Int64
			uses := statesFunc(func() ([]apply.State, error) {
				return []apply.State{{Current: settings.RevisionNumber(newest.Load())}}, nil
			})
			worker := expect.Must(apply.NewWorker(slog.New(slog.DiscardHandler), s.through(t, proxy.Address), uses))
			ctx, stop := context.WithCancel(t.Context())
			var group sync.WaitGroup
			group.Go(func() { _ = worker.Run(ctx) })
			defer group.Wait()
			defer stop()
			proxy.Stop()
			time.Sleep(outage)
			proxy.Start()
			start := time.Now()
			number := s.add(t, "a.example")
			newest.Store(int64(number))
			for s.results(t, number) != "applied" {
				time.Sleep(20 * time.Millisecond)
				if time.Since(start) > 12*time.Second {
					break
				}
			}
			if took := time.Since(start); took > longest {
				t.Errorf("the change took %s", took)
			}
		})
	}
}

// logged is a log that two goroutines can use.
type logged struct {
	mutex sync.Mutex
	text  strings.Builder
}

func (l *logged) Write(line []byte) (int, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return l.text.Write(line)
}

func (l *logged) String() string {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return l.text.String()
}

// line is the connection of a worker to PostgreSQL. It breaks at one message, as after a crash of the worker.
type line struct {
	listener net.Listener
	server   string
	// With deliver, PostgreSQL still gets the last message, but the worker gets no answer to it.
	deliver bool

	mutex  sync.Mutex
	left   int
	broken bool
	open   []net.Conn
}

func newLine(t *testing.T, server string, messages int, deliver bool) *line {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	expect.NoError(t, err)
	l := &line{listener: listener, server: server, deliver: deliver, left: messages}
	t.Cleanup(l.cut)
	go l.accept(t.Context())
	return l
}

func (l *line) accept(ctx context.Context) {
	for {
		worker, err := l.listener.Accept()
		if err != nil {
			return
		}
		var dialer net.Dialer
		database, err := dialer.DialContext(ctx, "tcp", l.server)
		if err != nil {
			_ = worker.Close()
			return
		}
		l.mutex.Lock()
		l.open = append(l.open, worker, database)
		l.mutex.Unlock()
		go func() { _, _ = io.Copy(worker, database) }()
		go l.pass(worker, database)
	}
}

// pass counts the messages of the worker. The driver writes the messages of one step at once.
func (l *line) pass(worker io.Reader, database io.Writer) {
	buffer := make([]byte, 64<<10)
	for {
		size, err := worker.Read(buffer)
		if err != nil {
			return
		}
		l.mutex.Lock()
		last := l.left == 0
		l.left--
		l.mutex.Unlock()
		if !last || l.deliver {
			_, _ = database.Write(buffer[:size])
		}
		if last {
			l.mutex.Lock()
			l.broken = true
			l.mutex.Unlock()
			l.cut()
			return
		}
	}
}

func (l *line) cut() {
	_ = l.listener.Close()
	l.mutex.Lock()
	defer l.mutex.Unlock()
	for _, connection := range l.open {
		_ = connection.Close()
	}
}

func (l *line) isBroken() bool {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return l.broken
}

// mailServer does what smtp-access does with the published list: it refuses one revision, and removes what the list refuses.
type mailServer struct {
	reader *apply.Store
	bad    settings.RevisionNumber
}

func (m mailServer) States(ctx context.Context) ([]apply.State, error) {
	list, err := m.reader.PublishedList(ctx)
	if err != nil {
		return nil, err
	}
	state := apply.State{Current: list.Current, Refused: map[settings.RevisionNumber]string{}, Removed: list.Refused}
	if m.bad != 0 {
		state.Current = list.NewestApplied
		if !slices.Contains(list.Refused, m.bad) {
			state.Refused[m.bad] = "cannotStoreRevision"
		}
	}
	return []apply.State{state}, nil
}

// through gives the store of a worker whose connection goes through another host and port.
func (s *system) through(t *testing.T, address string) *apply.Store {
	t.Helper()
	return expect.Must(apply.NewStore(s.database.OpenThrough(t, databasetest.Worker, address)))
}

func (s *system) newWorker(t *testing.T, servers apply.MailServers) *apply.Worker {
	t.Helper()
	return expect.Must(apply.NewWorker(slog.New(slog.DiscardHandler), s.publisher(t), servers))
}

// crash lets a worker work until its connection breaks, or until it has done all rounds. It reports if the connection broke.
func (s *system) crash(t *testing.T, servers apply.MailServers, messages int, deliver bool) bool {
	t.Helper()
	l := newLine(t, s.database.Server(), messages, deliver)
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	worker := expect.Must(apply.NewWorker(slog.New(slog.DiscardHandler), s.through(t, l.listener.Addr().String()), servers))
	for range rounds {
		if err := worker.Round(ctx); err != nil {
			if !l.isBroken() {
				t.Fatalf("message %d: %v", messages, err)
			}
			return true
		}
	}
	return l.isBroken()
}

// rounds are enough for a failure: refusal, then confirmation.
const rounds = 3

func (s *system) changes(t *testing.T, revisions ...settings.RevisionNumber) string {
	t.Helper()
	var all strings.Builder
	for _, revision := range revisions {
		change, err := s.reader.Change(t.Context(), revision)
		expect.NoError(t, err)
		_, _ = fmt.Fprintf(&all, "%+v\n", change)
	}
	return all.String()
}

// A worker crashes at each message to PostgreSQL, once before and once after the server got it.
// The next worker then ends each job, with the same result as without a crash (FR-031).
func TestACrashAtAnyStepLosesNoJobAndRepeatsNoEffect(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		refuse bool
		want   string
	}{
		"applied": {false, "applied, applied"},
		"failed":  {true, "failed cannotStoreRevision, failed baseRefused"},
	} {
		for _, deliver := range []bool{false, true} {
			_ = t.Run(fmt.Sprintf("%s, delivered %t", name, deliver), func(t *testing.T) {
				t.Parallel()
				s := newSystem(t)
				good := s.add(t, "good.example")
				s.round(t, apply.State{Current: good})
				broken := true
				for messages := 0; broken; messages++ {
					// Each one is a test of its own, so its connections end with it.
					passed := t.Run(fmt.Sprintf("message %d", messages), func(t *testing.T) {
						broken = s.crashOnce(t, good, messages, deliver, test.refuse, test.want)
					})
					// After a fault, the same step would fail again without end.
					if !passed || messages == 1000 {
						t.Fatalf("stopped after %d messages", messages)
					}
					if !broken && messages < 10 {
						t.Errorf("only %d messages", messages)
					}
				}
			})
		}
	}
}

// crashOnce does one apply with a crash, and reports if the worker came to that message.
func (s *system) crashOnce(t *testing.T, good settings.RevisionNumber, messages int, deliver, refuse bool, want string) bool {
	t.Helper()
	one, two := s.add(t, fmt.Sprintf("one-%d.example", messages)), s.add(t, fmt.Sprintf("two-%d.example", messages))
	servers := mailServer{reader: s.publications}
	if refuse {
		servers.bad = one
	}
	broken := s.crash(t, servers, messages, deliver)
	next := s.newWorker(t, servers)
	for range rounds {
		expect.NoError(t, next.Round(t.Context()))
	}
	expect.Equal(t, "results", s.results(t, one, two), want)
	// Also the times: no later round writes a result again.
	before := s.changes(t, good, one, two)
	expect.NoError(t, next.Round(t.Context()))
	expect.Equal(t, "records after one more round", s.changes(t, good, one, two), before)
	return broken
}

// A stop while the mail servers answer is the longest step of a round.
func TestAStopDuringTheQuestionLosesNoJob(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	ctx, stop := context.WithCancel(t.Context())
	stopped := s.newWorker(t, statesFunc(func() ([]apply.State, error) {
		stop()
		return nil, ctx.Err()
	}))
	if err := stopped.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v", err)
	}
	expect.Equal(t, "after the stop", s.results(t, first), "waiting")
	expect.NoError(t, s.newWorker(t, mailServer{reader: s.publications}).Round(t.Context()))
	expect.Equal(t, "after the next start", s.results(t, first), "applied")
}
