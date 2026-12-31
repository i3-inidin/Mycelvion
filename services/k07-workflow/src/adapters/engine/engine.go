// Package engine keeps runs going with Temporal (K07-D1), a program that is not ours
// (services/k07-temporal). It remembers durably when a run goes on, calls K07 then or when there is news for
// the run, and calls again while K07 cannot work. It gets identifiers and times only: what a run is and what
// it works with stays in the database of K07 (K07 LLD 4).
package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	sdklog "go.temporal.io/sdk/log"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	// workload is the name of the engine in certificates.
	workload = "k07-temporal"
	// namespace is where the engine keeps everything of K07.
	namespace = "mycelvion"
	// queue is where the engine puts the runs that go on.
	queue = "runs"
	// kept is how long the engine remembers a run that has ended, for whoever looks into a fault of the day
	// before.
	kept = 24 * time.Hour
	// answerTime bounds a question to the engine, signTime the one for a sign of life.
	answerTime, signTime = 10 * time.Second, 2 * time.Second
)

// Engine is the connection to Temporal.
type Engine struct {
	client    client.Client
	catalogue *problem.Catalogue
	log       *slog.Logger
	// refused is why the last connection was given up, if somebody else has answered. The client only says that
	// it has none.
	refused atomic.Pointer[error]
	// working are the parts of the unit that need the connection until they have ended.
	working sync.WaitGroup
}

// Connect waits until the engine answers and has a place for the runs. Afterwards the unit goes on without
// it: people see their runs and decide tasks, and the runs go on when the engine is back. So an outage is a
// notice in the health report.
func Connect(ctx context.Context, base *unit.Base) (*Engine, error) {
	address := base.Settings.Address("K07_TEMPORAL_ADDRESS")
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	place, err := endpoint(address)
	if err != nil {
		return nil, err
	}
	made := &Engine{catalogue: base.Catalogue, log: base.Log}
	options := client.Options{
		HostPort: place, Namespace: namespace, Identity: base.Name.Component,
		Logger: sdklog.NewStructuredLogger(base.Log),
		ConnectionOptions: client.ConnectionOptions{
			TLS: made.watch(base.Identity.ClientTLS(workload)),
			// Variables of the environment do not decide where a unit connects.
			DialOptions: []grpc.DialOption{grpc.WithNoProxy()},
		},
		// The engine needs to know nothing about the machine of K07.
		WorkerHeartbeatInterval: -1,
	}
	err = base.Await(ctx, workload, func(ctx context.Context) error { return made.connect(ctx, options) })
	if err != nil {
		return nil, err
	}
	base.Health.AddNotice("engine", func() error { return made.answers(ctx) })
	base.Go("engine", func(ctx context.Context) error {
		<-ctx.Done()
		made.working.Wait()
		made.client.Close()
		return nil
	})
	return made, nil
}

// endpoint returns host and port of an https address.
func endpoint(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	port := parsed.Port()
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(parsed.Hostname(), port), nil
}

// watch remembers why a certificate was refused.
func (e *Engine) watch(settings *tls.Config) *tls.Config {
	check := settings.VerifyConnection
	settings.VerifyConnection = func(state tls.ConnectionState) error {
		err := check(state)
		e.refused.Store(&err)
		return err
	}
	return settings
}

// connect opens the connection and prepares the namespace. Whoever has another certificate than the engine is
// no reason to wait, so the error says that.
func (e *Engine) connect(ctx context.Context, options client.Options) error {
	e.refused.Store(nil)
	opened, err := client.DialContext(ctx, options)
	if err != nil {
		if refusal := e.refused.Load(); refusal != nil {
			err = errors.Join(err, *refusal)
		}
		return e.fault(err)
	}
	if err := prepare(ctx, opened.WorkflowService()); err != nil {
		opened.Close()
		return e.fault(err)
	}
	e.client = opened
	return nil
}

// prepare makes the namespace unless it is there, and asks for something in it: a part of the engine learns
// of a new namespace a little later than the one that made it.
func prepare(ctx context.Context, service workflowservice.WorkflowServiceClient) error {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	_, err := service.RegisterNamespace(ctx, &workflowservice.RegisterNamespaceRequest{
		Namespace: namespace, Description: "Runs of workflows",
		WorkflowExecutionRetentionPeriod: durationpb.New(kept),
	})
	if _, there := errors.AsType[*serviceerror.NamespaceAlreadyExists](err); err != nil && !there {
		return err
	}
	_, err = service.DescribeTaskQueue(ctx, &workflowservice.DescribeTaskQueueRequest{
		Namespace: namespace, TaskQueue: &taskqueue.TaskQueue{Name: queue},
		TaskQueueType: enums.TASK_QUEUE_TYPE_WORKFLOW,
	})
	return err
}

// answers asks the engine for a sign of life.
func (e *Engine) answers(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, signTime)
	defer cancel()
	_, err := e.client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

// Wake tells the engine that there is news for a run; a new run begins with it. Soon afterwards the run
// advances. Whoever has news sends it until this returns no error: more than one message does no harm.
func (e *Engine) Wake(ctx context.Context, id string) error {
	options := client.StartWorkflowOptions{ID: id, TaskQueue: queue}
	_, err := e.client.SignalWithStartWorkflow(ctx, id, news, nil, options, loopName, id)
	if err != nil {
		return e.fault(err)
	}
	return nil
}

// fault says that the engine does not do its work.
func (e *Engine) fault(err error) error {
	return e.catalogue.New("unavailable.provider", problem.WithCause(err))
}
