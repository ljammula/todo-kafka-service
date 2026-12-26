// Command consumer applies todo creates and deletes to Postgres and evicts the cached list.
// Run alongside the API and the docker-compose kafka/postgres/redis
// services; see the repo's own Makefile "verify" target.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/cache"
	"todo-service/event"
	"todo-service/pgstore"
)

const (
	stopLimit  = 10 * time.Second // from the signal to the exit, whatever is stuck
	closeLimit = 3 * time.Second  // for closing the clients
)

func main() {
	brokers := strings.Split(getenv("KAFKA_BROKERS", "localhost:9094"), ",")
	created, deleted := event.Topics(os.Getenv("KAFKA_TOPIC"))
	dsn := os.Getenv("TODO_DATABASE_URL")
	if dsn == "" {
		log.Fatal("TODO_DATABASE_URL is required (e.g. postgres://todo:todo@localhost:5433/todo?sslmode=disable)")
	}

	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		log.Fatal("REDIS_ADDR is required (e.g. localhost:6380)")
	}
	rdb, err := cache.Connect(redisAddr)
	if err != nil {
		log.Fatalf("connect to redis: %v", err)
	}

	store, err := pgstore.New(dsn)
	if err != nil {
		log.Fatalf("connect to postgres: %v", err)
	}

	// Not earlier: until here a signal must end the process by itself, because
	// connecting can hang.
	ctx := stopOnSignal(stopLimit)

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:     brokers,
		GroupTopics: []string{created, deleted},
		GroupID:     "todo-consumer",
		// Without this, a consumer that joins the group before the topic
		// exists (created on the API's first publish, since nothing
		// here creates it up front) can stabilize its group generation
		// with zero partitions and never notice the topic appear --
		// silently consuming nothing forever. Found live: exactly this
		// sequence, against the real docker-compose broker.
		WatchPartitionChanges: true,
		// Close waits for the fetch in flight, which the broker holds for up
		// to MaxWait. The default, 10 s, is longer than closeLimit.
		MaxWait: 2 * time.Second,
	})

	log.Print("todo-consumer: reading create and delete events, writing to postgres")

	c := &consumer{
		created: created,
		deleted: deleted,
		src:     reader,
		store:   store,
		invalidate: func(ctx context.Context) error {
			return cache.InvalidateDurableList(ctx, rdb)
		},
		base: 500 * time.Millisecond,
		max:  10 * time.Second,
	}
	if err := c.Run(ctx); !stopped(ctx, err) {
		log.Fatalf("consumer: %v", err)
	}
	exitAfter(closeLimit)
	if err := errors.Join(reader.Close(), store.Close(), rdb.Close()); err != nil {
		log.Printf("todo-consumer: close clients: %v", err)
	}
}

// stopOnSignal returns a context that the first SIGTERM or interrupt ends.
// A second signal ends the process at once with 1, and so does limit running
// out, with 0.
func stopOnSignal(limit time.Duration) context.Context {
	ctx, stop := context.WithCancel(context.Background())
	// Two slots, so a second signal straight after the first is not lost.
	// signal.NotifyContext has only one and can drop it.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, func() {
		exitAfter(limit)
		log.Print("todo-consumer: stopping")
	})
	go func() {
		<-signals
		stop()
		<-signals
		os.Exit(1) // no log line first: a blocked stderr would hold up the exit
	}()
	return ctx
}

// exitAfter ends the process with 0 if a stop still runs after limit: a save
// can stay blocked on a silent Postgres although its context ended. That loses
// nothing, because an uncommitted message is read again.
func exitAfter(limit time.Duration) {
	time.AfterFunc(limit, func() {
		log.Print("todo-consumer: stop takes too long, exiting")
		os.Exit(0)
	})
}

// stopped reports whether Run ended because of the signal.
func stopped(ctx context.Context, err error) bool {
	return ctx.Err() != nil && errors.Is(err, context.Canceled)
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
