package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// SQSConfig configures the optional SQS-compatible queue adapter.
// RabbitMQ remains the default transport; SQS is an optional cloud-compatible transport.
type SQSConfig struct {
	Endpoint    string
	Region      string
	QueueURL    string
	DLQURL      string
	AccessKeyID string
	SecretKey   string
}

// SQSMessage represents a single received SQS delivery with its receipt handle.
type SQSMessage struct {
	MessageID     string
	ReceiptHandle string
	Job           JobMessage
}

// SQSTransport implements publish, receive, ack (delete), visibility extension,
// and DLQ forwarding against a local SQS-compatible emulator.
type SQSTransport struct {
	client   *sqs.Client
	queueURL string
	dlqURL   string
}

// NewSQSTransport initializes an SQS client pointed at the local emulator with dummy creds.
func NewSQSTransport(ctx context.Context, cfg SQSConfig) (*SQSTransport, error) {
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.AccessKeyID == "" {
		cfg.AccessKeyID = "test"
	}
	if cfg.SecretKey == "" {
		cfg.SecretKey = "test"
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("load sqs config: %w", err)
	}

	client := sqs.NewFromConfig(awsCfg, func(o *sqs.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})

	tr := &SQSTransport{
		client:   client,
		queueURL: cfg.QueueURL,
		dlqURL:   cfg.DLQURL,
	}
	if err := tr.EnsureQueues(ctx); err != nil {
		return nil, err
	}
	return tr, nil
}

// EnsureQueues creates the main queue and optional DLQ in the local emulator if absent.
func (s *SQSTransport) EnsureQueues(ctx context.Context) error {
	mainName := queueNameFromURL(s.queueURL, "eventforge-jobs")
	out, err := s.client.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName: aws.String(mainName),
		Attributes: map[string]string{
			"VisibilityTimeout": "30",
		},
	})
	if err != nil {
		return fmt.Errorf("ensure sqs queue %s: %w", mainName, err)
	}
	if out.QueueUrl != nil && *out.QueueUrl != "" {
		s.queueURL = *out.QueueUrl
	}

	if s.dlqURL != "" {
		dlqName := queueNameFromURL(s.dlqURL, "eventforge-jobs-dlq")
		dlqOut, dlqErr := s.client.CreateQueue(ctx, &sqs.CreateQueueInput{
			QueueName: aws.String(dlqName),
		})
		if dlqErr != nil {
			return fmt.Errorf("ensure sqs dlq %s: %w", dlqName, dlqErr)
		}
		if dlqOut.QueueUrl != nil && *dlqOut.QueueUrl != "" {
			s.dlqURL = *dlqOut.QueueUrl
		}
	}
	return nil
}

// Publish sends a JobMessage to SQS with runtime and priority message attributes.
func (s *SQSTransport) Publish(ctx context.Context, msg JobMessage) (string, error) {
	body, err := json.Marshal(msg)
	if err != nil {
		return "", err
	}
	out, err := s.client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(s.queueURL),
		MessageBody: aws.String(string(body)),
		MessageAttributes: map[string]types.MessageAttributeValue{
			"job_type": {DataType: aws.String("String"), StringValue: aws.String(msg.JobType)},
			"runtime":  {DataType: aws.String("String"), StringValue: aws.String(msg.RequestedRuntime)},
			"priority": {DataType: aws.String("Number"), StringValue: aws.String(fmt.Sprintf("%d", msg.Priority))},
		},
	})
	if err != nil {
		return "", fmt.Errorf("sqs send message: %w", err)
	}
	return aws.ToString(out.MessageId), nil
}

// Receive polls up to maxMessages from SQS using long polling.
func (s *SQSTransport) Receive(ctx context.Context, maxMessages int32, waitSeconds int32) ([]SQSMessage, error) {
	if maxMessages <= 0 {
		maxMessages = 1
	}
	if maxMessages > 10 {
		maxMessages = 10
	}
	out, err := s.client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:              aws.String(s.queueURL),
		MaxNumberOfMessages:   maxMessages,
		WaitTimeSeconds:       waitSeconds,
		MessageAttributeNames: []string{"All"},
	})
	if err != nil {
		return nil, fmt.Errorf("sqs receive: %w", err)
	}
	msgs := make([]SQSMessage, 0, len(out.Messages))
	for _, m := range out.Messages {
		var jm JobMessage
		if err := json.Unmarshal([]byte(aws.ToString(m.Body)), &jm); err != nil {
			continue
		}
		msgs = append(msgs, SQSMessage{
			MessageID:     aws.ToString(m.MessageId),
			ReceiptHandle: aws.ToString(m.ReceiptHandle),
			Job:           jm,
		})
	}
	return msgs, nil
}

// Ack deletes a successfully processed message from SQS.
func (s *SQSTransport) Ack(ctx context.Context, receiptHandle string) error {
	_, err := s.client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(s.queueURL),
		ReceiptHandle: aws.String(receiptHandle),
	})
	return err
}

// ExtendVisibility extends a message's visibility timeout while a worker is still executing it.
func (s *SQSTransport) ExtendVisibility(ctx context.Context, receiptHandle string, timeoutSeconds int32) error {
	_, err := s.client.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
		QueueUrl:          aws.String(s.queueURL),
		ReceiptHandle:     aws.String(receiptHandle),
		VisibilityTimeout: timeoutSeconds,
	})
	return err
}

// SendToDLQ forwards a poison or exhausted message to the configured SQS DLQ.
func (s *SQSTransport) SendToDLQ(ctx context.Context, msg JobMessage) error {
	if s.dlqURL == "" {
		return nil
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = s.client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(s.dlqURL),
		MessageBody: aws.String(string(body)),
	})
	return err
}

func queueNameFromURL(rawURL, fallback string) string {
	rawURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if rawURL == "" {
		return fallback
	}
	parts := strings.Split(rawURL, "/")
	if last := parts[len(parts)-1]; last != "" {
		return last
	}
	return fallback
}
