package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/tool"
)

type JobSVM struct {
	Name string `json:"name,omitempty"`
	UUID string `json:"uuid,omitempty"`
}

type JobError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type GetJobResponse struct {
	UUID        string     `json:"uuid"`
	Description string     `json:"description,omitempty"`
	State       string     `json:"state"`
	Message     string     `json:"message,omitempty"`
	Code        int        `json:"code,omitempty"`
	StartTime   *time.Time `json:"start_time,omitempty"`
	EndTime     *time.Time `json:"end_time,omitempty"`
	SVM         *JobSVM    `json:"svm,omitempty"`
	Error       *JobError  `json:"error,omitempty"`
}

func (a *App) GetJob(ctx context.Context, _ *mcp.CallToolRequest, p tool.GetJobParams) (*mcp.CallToolResult, GetJobResponse, error) {
	empty := GetJobResponse{}
	cluster := strings.TrimSpace(p.Cluster)
	if cluster == "" {
		return errorResult(errors.New("cluster_name is required")), empty, nil
	}
	jobUUID := strings.TrimSpace(p.JobUUID)
	if jobUUID == "" {
		return errorResult(errors.New("job_uuid is required")), empty, nil
	}

	a.locks.RLock(cluster)
	defer a.locks.RUnlock(cluster)

	client, err := a.getClient(cluster)
	if err != nil {
		return errorResult(err), empty, err
	}

	jr, err := client.GetJob(ctx, jobUUID)
	if err != nil {
		err = fmt.Errorf("failed to get job %s: %w", jobUUID, err)
		return errorResult(err), empty, err
	}

	resp := GetJobResponse{
		UUID:        jr.UUID,
		Description: jr.Description,
		State:       jr.State,
		Message:     jr.Message,
		Code:        jr.Code,
	}
	if resp.UUID == "" {
		resp.UUID = jobUUID
	}
	if !jr.StartTime.IsZero() {
		start := jr.StartTime
		resp.StartTime = &start
	}
	if !jr.EndTime.IsZero() {
		end := jr.EndTime
		resp.EndTime = &end
	}
	if jr.Svm.Name != "" || jr.Svm.UUID != "" {
		resp.SVM = &JobSVM{
			Name: jr.Svm.Name,
			UUID: jr.Svm.UUID,
		}
	}
	if jr.Error != nil {
		resp.Error = &JobError{
			Code:    jr.Error.Code,
			Message: jr.Error.Message,
		}
	}

	return nil, resp, nil
}
