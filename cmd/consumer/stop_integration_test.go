//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/event"
)

func mustEnv(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Fatalf("%s not set; run via `make verify-integration`", key)
	}
	return v
}

func TestSignalWhilePostgresHangs(t *testing.T) {
	mustEnv(t, "REDIS_ADDR")
	addr, connected := silentServer(t)
	c := startChild(t, "main", "TODO_DATABASE_URL=postgres://todo@"+addr+"/todo?sslmode=disable")
	connected()
	c.signal(syscall.SIGTERM)
	c.waitExit(2*time.Second, endedBySIGTERM)
}

// TestStopWhileSaveWaitsForLock stops a real consumer whose save waits for a
// lock that this test holds, then shows that a new one reads the message again.
func TestStopWhileSaveWaitsForLock(t *testing.T) {
	const (
		stopWithin = 15 * time.Second
		// A member that was killed, by an earlier run for instance, keeps its
		// place in the consumer group for 30 s.
		readWithin = 45 * time.Second
	)
	mustEnv(t, "REDIS_ADDR")
	db, err := sql.Open("postgres", mustEnv(t, "TODO_DATABASE_URL"))
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	id := fmt.Sprintf("consumer-stop-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(ctx, `DELETE FROM todos WHERE id = $1`, id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	publishTodo(ctx, t, id)

	lock, err := db.BeginTx(ctx, nil) // rolled back when ctx ends
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := lock.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, id); err != nil {
		t.Fatalf("hold lock: %v", err)
	}
	holds := func(query string) bool {
		t.Helper()
		var ok bool
		if err := db.QueryRowContext(ctx, query, id).Scan(&ok); err != nil {
			t.Fatalf("query postgres: %v", err)
		}
		return ok
	}
	// Postgres splits a 64-bit advisory lock key into classid and objid.
	saveWaits := func() bool {
		return holds(`SELECT EXISTS (SELECT 1 FROM pg_locks
			WHERE locktype = 'advisory' AND objsubid = 1 AND NOT granted
			AND (classid::bigint << 32) | objid::bigint = hashtextextended($1, 0))`)
	}
	stored := func() bool { return holds(`SELECT EXISTS (SELECT 1 FROM todos WHERE id = $1)`) }
	stop := func(c *child) {
		t.Helper()
		c.signal(syscall.SIGTERM)
		c.waitExit(stopWithin, exitedCleanly)
		if strings.Contains(c.output(), forcedLog) {
			t.Error("the consumer ended without closing its clients")
		}
	}

	first := startChild(t, "main", "KAFKA_TOPIC="+id)
	eventually(t, readWithin, "save waiting for the lock", saveWaits)
	stop(first)
	if saveWaits() || stored() {
		t.Fatal("the save outlived the stop")
	}

	if err := lock.Rollback(); err != nil {
		t.Fatalf("release lock: %v", err)
	}
	second := startChild(t, "main", "KAFKA_TOPIC="+id)
	eventually(t, readWithin, "row after a restart", stored)
	stop(second)
}

// publishTodo writes one create event to topics of its own, named after id.
func publishTodo(ctx context.Context, t *testing.T, id string) {
	t.Helper()
	addr := kafka.TCP(strings.Split(mustEnv(t, "KAFKA_BROKERS"), ",")...)
	client := &kafka.Client{Addr: addr, Timeout: 10 * time.Second}
	created, deleted := event.Topics(id)

	t.Cleanup(func() {
		resp, err := client.DeleteTopics(context.Background(), &kafka.DeleteTopicsRequest{Topics: []string{created, deleted}})
		if err == nil {
			err = errors.Join(resp.Errors[created], resp.Errors[deleted])
		}
		if err != nil {
			t.Errorf("delete topics: %v", err)
		}
	})
	resp, err := client.CreateTopics(ctx, &kafka.CreateTopicsRequest{Topics: []kafka.TopicConfig{
		{Topic: created, NumPartitions: 1, ReplicationFactor: 1},
		{Topic: deleted, NumPartitions: 1, ReplicationFactor: 1},
	}})
	if err == nil {
		err = errors.Join(resp.Errors[created], resp.Errors[deleted])
	}
	if err != nil {
		t.Fatalf("create topics: %v", err)
	}

	body, err := json.Marshal(event.TodoCreated{ID: id, Title: "stop check"})
	if err != nil {
		t.Fatalf("encode event: %v", err)
	}
	// The default, RequireNone, loses a write to a new topic without an error.
	w := &kafka.Writer{Addr: addr, Topic: created, RequiredAcks: kafka.RequireAll}
	if err := errors.Join(w.WriteMessages(ctx, kafka.Message{Key: []byte(id), Value: body}), w.Close()); err != nil {
		t.Fatalf("publish todo: %v", err)
	}
}
