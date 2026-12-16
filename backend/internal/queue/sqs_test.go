package queue

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQSTransportIntegration(t *testing.T) {
	endpoint := os.Getenv("SQS_ENDPOINT")
	if endpoint == "" {
		t.Skip("SQS_ENDPOINT not set; skipping live SQS emulator test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	suffix := uuid.New().String()[:8]
	tr, err := NewSQSTransport(ctx, SQSConfig{
		Endpoint:    endpoint,
		Region:      "us-east-1",
		QueueURL:    endpoint + "/000000000000/eventforge-test-" + suffix,
		DLQURL:      endpoint + "/000000000000/eventforge-test-dlq-" + suffix,
		AccessKeyID: "test",
		SecretKey:   "test",
	})
	if err != nil {
		t.Fatalf("new sqs transport: %v", err)
	}

	jobID := uuid.New().String()
	msg := JobMessage{
		SchemaVersion:     2,
		JobID:             jobID,
		JobType:           "file.checksum",
		Priority:          2,
		RequestedRuntime:  "rust",
		AttemptGeneration: 1,
		EnqueuedAt:        time.Now().UTC(),
	}

	msgID, err := tr.Publish(ctx, msg)
	if err != nil || msgID == "" {
		t.Fatalf("sqs publish failed: id=%q err=%v", msgID, err)
	}

	received, err := tr.Receive(ctx, 5, 2)
	if err != nil || len(received) == 0 {
		t.Fatalf("sqs receive failed: len=%d err=%v", len(received), err)
	}
	if received[0].Job.JobID != jobID {
		t.Fatalf("expected job_id %s, got %s", jobID, received[0].Job.JobID)
	}

	if err := tr.ExtendVisibility(ctx, received[0].ReceiptHandle, 45); err != nil {
		t.Fatalf("extend visibility failed: %v", err)
	}
	if err := tr.Ack(ctx, received[0].ReceiptHandle); err != nil {
		t.Fatalf("sqs ack failed: %v", err)
	}
	if err := tr.SendToDLQ(ctx, msg); err != nil {
		t.Fatalf("sqs dlq send failed: %v", err)
	}
}
