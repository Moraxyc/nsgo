package android

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// backgroundRefreshEnv is set to "1" by the runtime that starts the app where its manifest declares BackgroundRefreshService (background.refresh in nsgo.yaml), also for a process the service starts without a view.
const backgroundRefreshEnv = "NSGO_BACKGROUND_REFRESH"

// backgroundProcessingEnv is set to "1" by the runtime where its manifest declares background.processing.
const backgroundProcessingEnv = "NSGO_BACKGROUND_PROCESSING"

// pushEnv is set to "1" by the runtime where its manifest declares android.push.
const pushEnv = "NSGO_PUSH"

// widgetActionsEnv is set to "1" by the runtime where its manifest declares widgets, whose buttons' presses BackgroundRefreshService runs.
const widgetActionsEnv = "NSGO_WIDGET_ACTIONS"

// pushListWait bounds the wait for the runtime's list of push distributors.
const pushListWait = 10 * time.Second

// backgroundCommand is what Go sends BackgroundRefreshService as extBackgroundRefresh's JSON: a schedule or its cancel, a notification to show without a view, or the end of a run, before which a widget button's run says it took the press.
type backgroundCommand struct {
	Op string `json:"op"`
	// Interval is a schedule's period in milliseconds.
	Interval int64 `json:"interval,omitempty"`
	// Processing task constraints for schedule_processing.
	Earliest     int64 `json:"earliest,omitempty"`
	NeedsNetwork bool  `json:"needs_network,omitempty"`
	NeedsPower   bool  `json:"needs_power,omitempty"`
	// Run names the run a done ends, and OK says whether its handler succeeded.
	Run int64 `json:"run,omitempty"`
	OK  bool  `json:"ok,omitempty"`
	// Seq names a schedule or a notify, which the runtime's scheduled or notified answers.
	Seq uint64 `json:"seq,omitempty"`
	// A notify's notification, as ItemShowNotification carries it: At in Unix milliseconds, 0 for now.
	ID      string `json:"id,omitempty"`
	Title   string `json:"title,omitempty"`
	Body    string `json:"body,omitempty"`
	Silent  bool   `json:"silent,omitempty"`
	At      int64  `json:"at,omitempty"`
	Repeat  int    `json:"repeat,omitempty"`
	Actions string `json:"actions,omitempty"`
	Sound   string `json:"sound,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Image   string `json:"image,omitempty"`
	// A push_register's distributor, by its package name, the registration's instance, which a push_unregister names too, and its description.
	Distributor string `json:"distributor,omitempty"`
	Instance    string `json:"instance,omitempty"`
	Description string `json:"description,omitempty"`
}

// backgroundReport is what BackgroundRefreshService sends Go as msgBackgroundRefresh's JSON: a run to start or stop, or the answer to a schedule or a notify.
type backgroundReport struct {
	Op    string `json:"op"`
	Kind  string `json:"kind"`
	Run   int64  `json:"run"`
	Seq   uint64 `json:"seq"`
	Shown bool   `json:"shown"`
	// Events are what a push run is for.
	Events []driver.PushEvent `json:"events"`
	// Action is the widget button a widget run is for.
	Action string `json:"action"`
	// Distributors answers a push_distributors.
	Distributors []driver.PushDistributor `json:"distributors"`
	// Registrations answers a push_registrations.
	Registrations []driver.PushRegistration `json:"registrations"`
	// Error is a schedule's failure: unavailable where the manifest declares no BackgroundRefreshService, else what the system said; empty once the job is scheduled.
	Error string `json:"error"`
}

// backgroundUnavailable is the Error of a schedule the runtime could not ask for, as the manifest declares no BackgroundRefreshService or the system has no JobScheduler.
const backgroundUnavailable = "unavailable"

// backgroundRefresh is the Android host of core's background refresh, over the runtime's pipe.
type backgroundRefresh struct {
	send    func([]byte) error
	dataDir func() string
	store   func() any
	secrets driver.SecretStore

	// closed ends the waits for answers once the runtime is gone.
	closed chan struct{}

	mu      sync.Mutex
	seq     uint64
	answers map[uint64]chan backgroundReport
	runs    map[int64]context.CancelFunc
	ended   bool
}

func newBackgroundRefresh(send func([]byte) error, dataDir func() string, store func() any, secrets driver.SecretStore) *backgroundRefresh {
	return &backgroundRefresh{
		send:    send,
		dataDir: dataDir,
		store:   store,
		secrets: secrets,
		closed:  make(chan struct{}),
		answers: map[uint64]chan backgroundReport{},
		runs:    map[int64]context.CancelFunc{},
	}
}

// host is b as core reaches it for periodic refreshes.
func (b *backgroundRefresh) host() *driver.BackgroundRefreshHost {
	return &driver.BackgroundRefreshHost{
		Schedule: b.schedule,
		Cancel:   func() error { return b.command(backgroundCommand{Op: "cancel"}) },
		Notify:   b.notify,
		CloseNotification: func(id string) error {
			return b.command(backgroundCommand{Op: "close_notification", ID: id})
		},
		DataDir: b.dataDir,
		Store:   b.store,
		Secrets: b.secrets,
	}
}

// pushHost is b as core reaches it for push messages.
func (b *backgroundRefresh) pushHost() *driver.PushHost {
	return &driver.PushHost{
		Run: b.host(),
		Distributors: func() ([]driver.PushDistributor, error) {
			ctx, cancel := context.WithTimeout(context.Background(), pushListWait)
			defer cancel()
			r, err := b.ask(ctx, backgroundCommand{Op: "push_distributors"})
			return r.Distributors, pushHostError(err)
		},
		Registrations: func() ([]driver.PushRegistration, error) {
			ctx, cancel := context.WithTimeout(context.Background(), pushListWait)
			defer cancel()
			r, err := b.ask(ctx, backgroundCommand{Op: "push_registrations"})
			return r.Registrations, pushHostError(err)
		},
		Register: func(distributor, instance, description string) error {
			return pushHostError(b.command(backgroundCommand{Op: "push_register", Distributor: distributor, Instance: instance, Description: description}))
		},
		Unregister: func(instance string) error {
			return pushHostError(b.command(backgroundCommand{Op: "push_unregister", Instance: instance}))
		},
	}
}

func pushHostError(err error) error {
	if errors.Is(err, driver.ErrBackgroundRefreshUnavailable) {
		return driver.ErrPushUnavailable
	}
	return err
}

// processingHost is b as core reaches it for constrained background processing tasks.
func (b *backgroundRefresh) processingHost() *driver.BackgroundProcessingHost {
	return &driver.BackgroundProcessingHost{
		Schedule: b.scheduleProcessing,
		Cancel:   func() error { return b.command(backgroundCommand{Op: "cancel_processing"}) },
		Notify:   b.notify,
		DataDir:  b.dataDir,
		Store:    b.store,
		Secrets:  b.secrets,
	}
}

func (b *backgroundRefresh) command(c backgroundCommand) error {
	msg, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return b.send(msg)
}

// schedule asks for the periodic job and returns once the runtime says whether the system took it.
func (b *backgroundRefresh) schedule(every time.Duration) error {
	r, err := b.ask(context.Background(), backgroundCommand{Op: "schedule", Interval: every.Milliseconds()})
	if err != nil {
		return err
	}
	switch r.Error {
	case "":
		return nil
	case backgroundUnavailable:
		return driver.ErrBackgroundRefreshUnavailable
	default:
		return errors.New("background refresh: " + r.Error)
	}
}

func (b *backgroundRefresh) scheduleProcessing(opts driver.BackgroundProcessingOptions) error {
	r, err := b.ask(context.Background(), backgroundCommand{
		Op:           "schedule_processing",
		Earliest:     opts.Earliest.Milliseconds(),
		NeedsNetwork: opts.NeedsNetwork,
		NeedsPower:   opts.NeedsPower,
	})
	if err != nil {
		if errors.Is(err, driver.ErrBackgroundRefreshUnavailable) {
			return driver.ErrBackgroundProcessingUnavailable
		}
		return err
	}
	switch r.Error {
	case "":
		return nil
	case backgroundUnavailable:
		return driver.ErrBackgroundProcessingUnavailable
	default:
		return errors.New("background processing: " + r.Error)
	}
}

func (b *backgroundRefresh) notify(ctx context.Context, n driver.Notification) (bool, error) {
	c := backgroundCommand{Op: "notify", ID: n.ID, Title: n.Title, Body: n.Body, Silent: n.Silent,
		Repeat: int(n.Repeat), Actions: notificationOptionsJSON(&n), Sound: n.Sound.File}
	if !n.At.IsZero() {
		c.At = n.At.UnixMilli()
	}
	if hasNotificationImages(&n) {
		imgCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		c.Icon = base64.StdEncoding.EncodeToString(encodeNotificationImage(imgCtx, n.Icon))
		c.Image = base64.StdEncoding.EncodeToString(encodeNotificationImage(imgCtx, n.Image))
		cancel()
	}
	r, err := b.ask(ctx, c)
	return r.Shown, err
}

// ask sends c under a new Seq and waits for the runtime's answer to it, no longer than ctx or the runtime lasts.
func (b *backgroundRefresh) ask(ctx context.Context, c backgroundCommand) (backgroundReport, error) {
	answer := make(chan backgroundReport, 1)
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return backgroundReport{}, driver.ErrBackgroundRefreshUnavailable
	}
	b.seq++
	c.Seq = b.seq
	b.answers[c.Seq] = answer
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.answers, c.Seq)
		b.mu.Unlock()
	}()
	if err := b.command(c); err != nil {
		return backgroundReport{}, err
	}
	select {
	case r := <-answer:
		return r, nil
	case <-ctx.Done():
		return backgroundReport{}, ctx.Err()
	case <-b.closed:
		return backgroundReport{}, driver.ErrBackgroundRefreshUnavailable
	}
}

// report takes one of the runtime's reports, starting a run on a goroutine of its own.
func (b *backgroundRefresh) report(payload []byte) {
	var r backgroundReport
	if err := json.Unmarshal(payload, &r); err != nil {
		logging.Errorf("nsgo: background refresh report: %v", err)
		return
	}
	switch r.Op {
	case "run":
		ctx, cancel := context.WithCancel(context.Background())
		b.mu.Lock()
		b.runs[r.Run] = cancel
		b.mu.Unlock()
		go b.run(ctx, r)
	case "stop":
		b.mu.Lock()
		cancel := b.runs[r.Run]
		b.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	case "scheduled", "notified", "distributors", "registrations":
		b.mu.Lock()
		answer := b.answers[r.Seq]
		delete(b.answers, r.Seq)
		b.mu.Unlock()
		if answer != nil {
			answer <- r
		}
	}
}

func (b *backgroundRefresh) run(ctx context.Context, r backgroundReport) {
	id, kind := r.Run, r.Kind
	var err error
	var noHandler bool
	cancelOp := "cancel"
	switch kind {
	case "processing":
		err = driver.RunBackgroundProcessing(ctx)
		noHandler = errors.Is(err, driver.ErrNoBackgroundProcessingHandler)
		cancelOp = "cancel_processing"
	case "push":
		err = driver.RunPush(ctx, r.Events)
		noHandler = errors.Is(err, driver.ErrNoPushHandler)
		// Its job ends with its events.
		cancelOp = ""
	case "widget":
		err = driver.RunWidgetAction(ctx, r.Action, func() error { return b.command(backgroundCommand{Op: "took", Run: id}) })
		noHandler = errors.Is(err, driver.ErrNoWidgetActionHandler)
		cancelOp = ""
	default:
		err = driver.RunBackgroundRefresh(ctx)
		noHandler = errors.Is(err, driver.ErrNoBackgroundRefreshHandler)
	}
	b.mu.Lock()
	cancel := b.runs[id]
	delete(b.runs, id)
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	// An app without a handler has nothing to retry: the run ends as done and the job it can never serve is cancelled, rather than retried with backoff, each retry perhaps starting the app's process.
	if err != nil && !errors.Is(err, context.Canceled) {
		logging.Errorf("nsgo: background %s: %v", kindOrRefresh(kind), err)
	}
	if err := b.command(backgroundCommand{Op: "done", Run: id, OK: err == nil || noHandler}); err != nil {
		logging.Errorf("nsgo: background %s: %v", kindOrRefresh(kind), err)
	}
	if noHandler && cancelOp != "" {
		if err := b.command(backgroundCommand{Op: cancelOp}); err != nil {
			logging.Errorf("nsgo: background %s: %v", kindOrRefresh(kind), err)
		}
	}
}

func kindOrRefresh(kind string) string {
	if kind == "processing" || kind == "push" || kind == "widget" {
		return kind
	}
	return "refresh"
}

// close stops every run and every wait for an answer, as the runtime is gone.
func (b *backgroundRefresh) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended {
		return
	}
	b.ended = true
	close(b.closed)
	for _, cancel := range b.runs {
		cancel()
	}
}
