package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/EdgeNet-project/nodemanager/internal/config"
)

type Worker struct {
	endpoint string
	client   *http.Client
}

func NewWorker(endpoint string) *Worker {
	return &Worker{
		endpoint: endpoint,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func NewWorkerFromConfig(cfg *config.Config) (*Worker, error) {
	endpoint := cfg.LoggingServerEndpoint.Host

	if endpoint == "" {
		return nil, fmt.Errorf(
			"Logging Host Config is not set",
		)
	}

	parsed, err := url.ParseRequestURI(endpoint)
	if err != nil {
		return nil, fmt.Errorf(
			"invalid logging endpoint: %w", err,
		)
	}

	if (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" {
		return nil, fmt.Errorf(
			"logging endpoint must be a valid HTTP/HTTPS URL",
		)
	}

	return NewWorker(endpoint), nil
}

// Run continuously consumes events from the logger queue.
func (w *Worker) Run(ctx context.Context, queue <-chan LogEvent) {
	for {
		select {
		case <-ctx.Done():
			return

		case event, ok := <-queue:
			if !ok {
				return
			}
			err := w.processWithRetry(ctx, event)

			if event.Ack != nil {
				select {
				case event.Ack <- err:
				default:
				}
			}
		}
	}
}

// processWithRetry attempts to deliver an event multiple times, then given to the process func.
func (w *Worker) processWithRetry(
	ctx context.Context,
	event LogEvent,
) error {
	const maxRetries = 3

	var err error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		err = w.process(ctx, event)

		if err == nil {
			return nil
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if attempt == maxRetries {
			break
		}

		delay := time.Second * time.Duration(1<<attempt)

		timer := time.NewTimer(delay)

		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()

		case <-timer.C:
		}
	}

	return fmt.Errorf(
		"failed to deliver event after %d attempts: %w",
		maxRetries+1,
		err,
	)
}

// process serializes and sends an individual event.
func (w *Worker) process(
	ctx context.Context,
	event LogEvent,
) error {
	payload, err := json.Marshal(event)
	if err != nil {
		fmt.Printf(
			"[%s] [Worker] Error marshaling event %s: %v\nEvent: %+v\n",
			time.Now().Format(time.RFC3339),
			event.ID,
			err,
			event,
		)
		return fmt.Errorf(
			"failed to serialize log event: %w", err,
		)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		w.endpoint,
		bytes.NewBuffer(payload),
	)
	if err != nil {
		return fmt.Errorf(
			"failed to create HTTP request: %w", err,
		)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf(
			"failed to send log event: %w", err,
		)
	}

	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(
			io.LimitReader(resp.Body, 4096),
		)

		return fmt.Errorf(
			"logging server returned status %d: %s",
			resp.StatusCode,
			string(body),
		)
	}

	// Drain response body to allow HTTP connection reuse.
	_, _ = io.Copy(io.Discard, resp.Body)

	return nil
}
