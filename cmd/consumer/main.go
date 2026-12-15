// Command consumer reads TodoCreated events off Kafka and materializes
// them into Postgres -- the worker half of POST /todos -> Kafka ->
// Postgres -- then invalidates the API's Redis cache of the durable list.
// Run alongside the API and the docker-compose kafka/postgres/redis
// services; see the repo's own Makefile "verify" target.
package main

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/cache"
	"todo-service/event"
	"todo-service/pgstore"
)

func main() {
	brokers := strings.Split(getenv("KAFKA_BROKERS", "localhost:9094"), ",")
	topic := getenv("KAFKA_TOPIC", event.TodosCreatedTopic)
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
	defer rdb.Close()

	store, err := pgstore.New(dsn)
	if err != nil {
		log.Fatalf("connect to postgres: %v", err)
	}
	defer store.Close()

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers: brokers,
		Topic:   topic,
		GroupID: "todo-consumer",
		// Without this, a consumer that joins the group before the topic
		// exists (created on the API's first publish, since nothing
		// here creates it up front) can stabilize its group generation
		// with zero partitions and never notice the topic appear --
		// silently consuming nothing forever. Found live: exactly this
		// sequence, against the real docker-compose broker.
		WatchPartitionChanges: true,
	})
	defer reader.Close()

	log.Printf("todo-consumer: reading topic %q from %v, writing to postgres", topic, brokers)

	c := &consumer{
		src:   reader,
		store: store,
		invalidate: func(ctx context.Context) error {
			return cache.InvalidateDurableList(ctx, rdb)
		},
		base: 500 * time.Millisecond,
		max:  10 * time.Second,
	}
	log.Fatalf("consumer: %v", c.Run(context.Background()))
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
