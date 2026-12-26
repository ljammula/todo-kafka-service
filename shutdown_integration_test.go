//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/event"
)

// TestAPIStopFinishesRunningPublish stops the real API while POST /todos
// publishes to the real Kafka: the client gets its 201 and the event is there.
func TestAPIStopFinishesRunningPublish(t *testing.T) {
	brokersEnv := requireEnv(t, "KAFKA_BROKERS")
	brokers := strings.Split(brokersEnv, ",")
	topic := fmt.Sprintf("todo-service.verify-stop.%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	// Created up front, because the first publish to a new topic takes seconds.
	if err := createTopic(ctx, brokers, topic); err != nil {
		t.Fatalf("create topic: %v", err)
	}

	api := startAPI(t, buildAPI(t), freePort(t),
		"REDIS_ADDR="+requireEnv(t, "REDIS_ADDR"),
		"TODO_DATABASE_URL="+requireEnv(t, "TODO_DATABASE_URL"),
		"KAFKA_BROKERS="+brokersEnv,
		"KAFKA_TOPIC="+topic)
	api.waitListening(t)
	const body = `{"title":"publish during a stop"}`
	post := startPost(t, api.addr, len(body))
	// The writer waits about 1 s to fill a batch, so the signal arrives while
	// the publish runs.
	post.send(t, body)
	api.signal(t, syscall.SIGTERM)

	status, answer := post.answer(t)
	if status != http.StatusCreated {
		t.Fatalf("response = %d %q, want 201", status, answer)
	}
	var todo Todo
	if err := json.Unmarshal([]byte(answer), &todo); err != nil {
		t.Fatalf("decode %q: %v", answer, err)
	}
	if code := api.exitCode(t, testWait); code != 0 {
		t.Errorf("exit status = %d, want 0", code)
	}

	conn, err := kafka.DialLeader(ctx, "tcp", brokers[0], topic, 0)
	if err != nil {
		t.Fatalf("dial topic leader: %v", err)
	}
	defer conn.Close()
	if last, err := conn.ReadLastOffset(); err != nil || last != 1 {
		t.Fatalf("messages in the topic = %d (err %v), want 1", last, err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(testWait)); err != nil {
		t.Fatal(err)
	}
	msg, err := conn.ReadMessage(1 << 20)
	if err != nil {
		t.Fatalf("read the event: %v", err)
	}
	var evt event.TodoCreated
	if err := json.Unmarshal(msg.Value, &evt); err != nil {
		t.Fatalf("decode %q: %v", msg.Value, err)
	}
	if evt.ID != todo.ID || evt.Title != todo.Title {
		t.Errorf("event = %+v, want the todo %+v", evt, todo)
	}
}
