package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
)

type writeInfoKey struct{}

// WriteInfo collects resource identifiers and async job metadata observed during
// one or more ONTAP REST write calls on a request context.
type WriteInfo struct {
	mu      sync.Mutex
	UUID    string
	JobUUID string
	State   string
}

// Snapshot returns a copy of the collected metadata safe to read concurrently.
func (w *WriteInfo) Snapshot() (uuid, jobUUID, state string) {
	if w == nil {
		return "", "", ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.UUID, w.JobUUID, w.State
}

// WithWriteInfo attaches a fresh WriteInfo collector to ctx so write methods on
// Client can report resolved resource UUIDs, ONTAP response UUIDs, and async job UUIDs.
func WithWriteInfo(ctx context.Context) (context.Context, *WriteInfo) {
	info := &WriteInfo{}
	return context.WithValue(ctx, writeInfoKey{}, info), info
}

func writeInfoFromContext(ctx context.Context) *WriteInfo {
	if ctx == nil {
		return nil
	}
	info, _ := ctx.Value(writeInfoKey{}).(*WriteInfo)
	return info
}

func recordUUID(ctx context.Context, uuid string) {
	uuid = strings.TrimSpace(uuid)
	if uuid == "" {
		return
	}
	if info := writeInfoFromContext(ctx); info != nil {
		info.mu.Lock()
		info.UUID = uuid
		info.mu.Unlock()
	}
}

func recordJob(ctx context.Context, jobUUID string) {
	jobUUID = strings.TrimSpace(jobUUID)
	if jobUUID == "" {
		return
	}
	if info := writeInfoFromContext(ctx); info != nil {
		info.mu.Lock()
		info.JobUUID = jobUUID
		info.mu.Unlock()
	}
}

type writeResponseEnvelope struct {
	UUID  string `json:"uuid"`
	State string `json:"state"`
	Job   *struct {
		UUID string `json:"uuid"`
	} `json:"job"`
	Records []struct {
		UUID  string `json:"uuid"`
		State string `json:"state"`
	} `json:"records"`
}

// recordResponseBody parses common ONTAP write response shapes and records any
// resource UUID, job UUID, or resource state present. Empty or non-JSON bodies are ignored.
func recordResponseBody(ctx context.Context, body []byte) {
	info := writeInfoFromContext(ctx)
	if info == nil || len(bytes.TrimSpace(body)) == 0 {
		return
	}
	var env writeResponseEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return
	}

	uuid := strings.TrimSpace(env.UUID)
	state := strings.TrimSpace(env.State)
	if len(env.Records) > 0 {
		if uuid == "" {
			uuid = strings.TrimSpace(env.Records[0].UUID)
		}
		if state == "" {
			state = strings.TrimSpace(env.Records[0].State)
		}
	}
	jobUUID := ""
	if env.Job != nil {
		jobUUID = strings.TrimSpace(env.Job.UUID)
	}

	info.mu.Lock()
	if uuid != "" {
		info.UUID = uuid
	}
	if jobUUID != "" {
		info.JobUUID = jobUUID
	}
	if state != "" {
		info.State = state
	}
	info.mu.Unlock()
}
